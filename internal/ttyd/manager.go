package ttyd

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

var portPattern = regexp.MustCompile(`Listening on port: ([0-9]+)`)

type SessionChecker interface {
	HasSession(ctx context.Context, sessionName string) (bool, error)
}

type ProcessInfo struct {
	SessionName string
	BasePath    string
	Port        int
	StartedAt   time.Time
	Command     *exec.Cmd
	TargetURL   *url.URL
	ready       chan struct{}
	err         error
}

type Manager struct {
	mu               sync.Mutex
	logger           *log.Logger
	ttydBin          string
	tmuxBin          string
	checker          SessionChecker
	processes        map[string]*ProcessInfo
	recentSessions   []string
	maxWarmProcesses int
}

func NewManager(ttydBin, tmuxBin string, checker SessionChecker, logger *log.Logger) *Manager {
	if strings.TrimSpace(ttydBin) == "" {
		ttydBin = "ttyd"
	}
	if strings.TrimSpace(tmuxBin) == "" {
		tmuxBin = "tmux"
	}
	return &Manager{
		logger:           logger,
		ttydBin:          ttydBin,
		tmuxBin:          tmuxBin,
		checker:          checker,
		processes:        map[string]*ProcessInfo{},
		maxWarmProcesses: 5,
	}
}

func (m *Manager) Ensure(ctx context.Context, sessionName string) (*url.URL, error) {
	exists, err := m.checker.HasSession(ctx, sessionName)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, fmt.Errorf("tmux session %q does not exist", sessionName)
	}

	m.mu.Lock()
	if proc, ok := m.processes[sessionName]; ok {
		m.touchSessionLocked(sessionName)
		ready := proc.ready
		m.mu.Unlock()
		<-ready
		if proc.err != nil {
			return nil, proc.err
		}
		return proc.TargetURL, nil
	}

	proc := &ProcessInfo{
		SessionName: sessionName,
		BasePath:    BasePathForSession(sessionName),
		StartedAt:   time.Now().UTC(),
		ready:       make(chan struct{}),
	}
	m.processes[sessionName] = proc
	m.mu.Unlock()

	err = m.start(ctx, proc)
	m.mu.Lock()
	if err != nil {
		proc.err = err
		delete(m.processes, sessionName)
	} else {
		proc.err = nil
		m.touchSessionLocked(sessionName)
		m.trimWarmProcessesLocked()
	}
	close(proc.ready)
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return proc.TargetURL, nil
}

func (m *Manager) StopSession(sessionName string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked(sessionName)
}

func (m *Manager) start(_ context.Context, proc *ProcessInfo) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := exec.Command(m.ttydBin,
		"--port", "0",
		"--writable",
		"--client-option", "disableLeaveAlert=true",
		"--base-path", proc.BasePath,
		m.tmuxBin, "attach-session", "-t", proc.SessionName,
	)
	proc.Command = cmd

	portCh := make(chan int, 1)
	logger := &lineBufferWriter{onLine: func(line string) {
		m.logger.Printf("ttyd[%s] %s", proc.SessionName, line)
		if port, ok := ParseListeningPort(line); ok {
			select {
			case portCh <- port:
			default:
			}
		}
	}}
	cmd.Stdout = logger
	cmd.Stderr = logger

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start ttyd for %q: %w", proc.SessionName, err)
	}

	exitCh := make(chan error, 1)
	go func() {
		exitCh <- cmd.Wait()
	}()

	select {
	case port := <-portCh:
		proc.Port = port
		proc.TargetURL = &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
		go m.awaitExit(proc, exitCh)
		return nil
	case err := <-exitCh:
		if err == nil {
			return fmt.Errorf("ttyd for %q exited before becoming ready", proc.SessionName)
		}
		return fmt.Errorf("ttyd for %q exited during startup: %w", proc.SessionName, err)
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		<-exitCh
		return fmt.Errorf("timed out waiting for ttyd for %q", proc.SessionName)
	}
}

func (m *Manager) awaitExit(proc *ProcessInfo, exitCh <-chan error) {
	err := <-exitCh
	if err != nil {
		m.logger.Printf("ttyd[%s] exited: %v", proc.SessionName, err)
	} else {
		m.logger.Printf("ttyd[%s] exited", proc.SessionName)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if current, ok := m.processes[proc.SessionName]; ok && current == proc {
		delete(m.processes, proc.SessionName)
	}
	m.removeRecentSessionLocked(proc.SessionName)
}

func (m *Manager) StopMissing(activeSessions map[string]struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for name := range m.processes {
		if _, ok := activeSessions[name]; ok {
			continue
		}
		m.stopLocked(name)
	}
}

func (m *Manager) stopLocked(sessionName string) {
	proc, ok := m.processes[sessionName]
	if !ok {
		m.removeRecentSessionLocked(sessionName)
		return
	}
	if proc.Command != nil && proc.Command.Process != nil {
		_ = proc.Command.Process.Signal(syscall.SIGTERM)
	}
	delete(m.processes, sessionName)
	m.removeRecentSessionLocked(sessionName)
}

func (m *Manager) touchSessionLocked(sessionName string) {
	m.removeRecentSessionLocked(sessionName)
	m.recentSessions = append(m.recentSessions, sessionName)
}

func (m *Manager) removeRecentSessionLocked(sessionName string) {
	if len(m.recentSessions) == 0 {
		return
	}
	filtered := m.recentSessions[:0]
	for _, name := range m.recentSessions {
		if name != sessionName {
			filtered = append(filtered, name)
		}
	}
	m.recentSessions = filtered
}

func (m *Manager) trimWarmProcessesLocked() {
	if m.maxWarmProcesses <= 0 {
		return
	}
	for len(m.processes) > m.maxWarmProcesses && len(m.recentSessions) > 0 {
		evict := m.recentSessions[0]
		m.stopLocked(evict)
	}
}

func (m *Manager) ProxyFor(target *url.URL) *httputil.ReverseProxy {
	proxy := httputil.NewSingleHostReverseProxy(target)
	originalDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		originalDirector(req)
		req.Host = target.Host
	}
	proxy.ErrorLog = log.New(logWriter{logger: m.logger}, "proxy ", 0)
	return proxy
}

func BasePathForSession(sessionName string) string {
	return "/terminal/" + url.PathEscape(sessionName)
}

func ParseListeningPort(line string) (int, bool) {
	match := portPattern.FindStringSubmatch(line)
	if len(match) != 2 {
		return 0, false
	}
	var port int
	_, err := fmt.Sscanf(match[1], "%d", &port)
	if err != nil {
		return 0, false
	}
	return port, true
}

type lineBufferWriter struct {
	mu     sync.Mutex
	buf    strings.Builder
	onLine func(string)
}

func (w *lineBufferWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	for _, b := range p {
		if b == '\n' {
			w.flushLocked()
			continue
		}
		w.buf.WriteByte(b)
	}
	return len(p), nil
}

func (w *lineBufferWriter) flushLocked() {
	if w.buf.Len() == 0 {
		return
	}
	w.onLine(strings.TrimSpace(w.buf.String()))
	w.buf.Reset()
}

type logWriter struct {
	logger *log.Logger
}

func (w logWriter) Write(p []byte) (int, error) {
	w.logger.Print(strings.TrimSpace(string(p)))
	return len(p), nil
}
