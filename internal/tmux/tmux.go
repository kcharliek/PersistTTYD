package tmux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const listFormat = "#{session_name}\t#{session_attached}\t#{session_windows}\t#{session_created_string}\t#{session_activity}"
const windowActivityFormat = "#{session_name}\t#{window_activity}"

var sessionNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

type Session struct {
	Name             string    `json:"name"`
	AttachedCount    int       `json:"attachedCount"`
	WindowCount      int       `json:"windowCount"`
	CreatedAt        string    `json:"createdAt,omitempty"`
	ConnectURL       string    `json:"connectUrl"`
	Managed          bool      `json:"managed"`
	HasLLMProcess    bool      `json:"hasLlmProcess"`
	ActivityStatus   string    `json:"activityStatus,omitempty"`
	ActivityDetail   string    `json:"activityDetail,omitempty"`
	LastVisualAt     string    `json:"lastVisualAt,omitempty"`
	LastMeaningfulAt string    `json:"lastMeaningfulAt,omitempty"`
	ActivityUnix     int64     `json:"-"`
	SeenAt           time.Time `json:"-"`
}

type Service struct {
	Bin string
	mu  sync.RWMutex

	sessionStartDir string
	activityTracker *ActivityTracker
}

func NewService(bin string, sessionStartDir string) *Service {
	if strings.TrimSpace(bin) == "" {
		bin = "tmux"
	}
	return &Service{
		Bin:             bin,
		sessionStartDir: strings.TrimSpace(sessionStartDir),
		activityTracker: NewActivityTracker(bin),
	}
}

func (s *Service) SessionStartDir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sessionStartDir
}

func (s *Service) SetSessionStartDir(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionStartDir = strings.TrimSpace(dir)
}

func (s *Service) ListSessions(ctx context.Context) ([]Session, error) {
	cmd := exec.CommandContext(ctx, s.Bin, "list-sessions", "-F", listFormat)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if exitError := new(exec.ExitError); errors.As(err, &exitError) && strings.Contains(stderr.String(), "no server running") {
			return []Session{}, nil
		}
		return nil, fmt.Errorf("tmux list-sessions failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	return ParseSessions(stdout.String())
}

func (s *Service) HasSession(ctx context.Context, sessionName string) (bool, error) {
	if err := ValidateSessionName(sessionName); err != nil {
		return false, err
	}

	cmd := exec.CommandContext(ctx, s.Bin, "has-session", "-t", sessionName)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return true, nil
	}

	var exitError *exec.ExitError
	if errors.As(err, &exitError) {
		return false, nil
	}

	return false, fmt.Errorf("tmux has-session failed: %w: %s", err, strings.TrimSpace(stderr.String()))
}

func (s *Service) CreateSession(ctx context.Context, sessionName string) error {
	if err := ValidateSessionName(sessionName); err != nil {
		return err
	}

	args := []string{"new-session", "-d", "-s", sessionName}
	if sessionStartDir := s.SessionStartDir(); sessionStartDir != "" {
		args = append(args, "-c", sessionStartDir)
	}

	cmd := exec.CommandContext(ctx, s.Bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tmux new-session failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (s *Service) KillSession(ctx context.Context, sessionName string) error {
	if err := ValidateSessionName(sessionName); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, s.Bin, "kill-session", "-t", sessionName)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tmux kill-session failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (s *Service) HydrateManagedActivity(ctx context.Context, sessions []Session, managed map[string]struct{}) error {
	windowActivity, err := s.ListManagedWindowActivity(ctx, managed)
	if err != nil {
		if hydrateErr := s.activityTracker.Hydrate(ctx, sessions, managed, nil); hydrateErr != nil {
			return hydrateErr
		}
		return err
	}
	return s.activityTracker.Hydrate(ctx, sessions, managed, windowActivity)
}

func (s *Service) ListManagedWindowActivity(ctx context.Context, managed map[string]struct{}) (map[string]int64, error) {
	if len(managed) == 0 {
		return nil, nil
	}

	cmd := exec.CommandContext(ctx, s.Bin, "list-windows", "-a", "-F", windowActivityFormat)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("tmux list-windows failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	activity, err := ParseManagedWindowActivity(stdout.String(), managed)
	if err != nil {
		return nil, err
	}
	return activity, nil
}

func ParseManagedWindowActivity(output string, managed map[string]struct{}) (map[string]int64, error) {
	output = strings.TrimRight(output, "\n")
	if output == "" || len(managed) == 0 {
		return map[string]int64{}, nil
	}

	activity := make(map[string]int64, len(managed))
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}

		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid tmux window line: %q", line)
		}
		if _, ok := managed[parts[0]]; !ok {
			continue
		}

		activityUnix, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid window activity time for %q: %w", parts[0], err)
		}
		if activityUnix > activity[parts[0]] {
			activity[parts[0]] = activityUnix
		}
	}

	return activity, nil
}

func ValidateSessionName(sessionName string) error {
	sessionName = strings.TrimSpace(sessionName)
	if sessionName == "" {
		return errors.New("session name is required")
	}
	if len(sessionName) > 64 {
		return errors.New("session name must be 64 characters or fewer")
	}
	if !sessionNamePattern.MatchString(sessionName) {
		return errors.New("session name may contain only letters, numbers, dot, underscore, and hyphen")
	}
	return nil
}

func ParseSessions(output string) ([]Session, error) {
	output = strings.TrimRight(output, "\n")
	if output == "" {
		return []Session{}, nil
	}

	lines := strings.Split(output, "\n")

	sessions := make([]Session, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}

		parts := strings.SplitN(line, "\t", 5)
		if len(parts) != 5 {
			return nil, fmt.Errorf("invalid tmux session line: %q", line)
		}

		attached, err := strconv.Atoi(parts[1])
		if err != nil {
			return nil, fmt.Errorf("invalid attached count for %q: %w", parts[0], err)
		}

		windows, err := strconv.Atoi(parts[2])
		if err != nil {
			return nil, fmt.Errorf("invalid window count for %q: %w", parts[0], err)
		}

		activityUnix, err := strconv.ParseInt(parts[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid activity time for %q: %w", parts[0], err)
		}

		sessions = append(sessions, Session{
			Name:          parts[0],
			AttachedCount: attached,
			WindowCount:   windows,
			CreatedAt:     parts[3],
			ActivityUnix:  activityUnix,
			SeenAt:        time.Now().UTC(),
		})
	}

	return sessions, nil
}
