package tmux

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	ActivityStatusActive   = "active"
	ActivityStatusInactive = "inactive"
)

const activityWindow = 10 * time.Second

type activitySnapshot struct {
	LastActivityUnix int64
	LastActiveAt     time.Time
}

type ActivityTracker struct {
	bin string
	now func() time.Time

	mu     sync.Mutex
	states map[string]*activitySnapshot
}

func NewActivityTracker(bin string) *ActivityTracker {
	if strings.TrimSpace(bin) == "" {
		bin = "tmux"
	}
	return &ActivityTracker{
		bin:    bin,
		now:    time.Now,
		states: make(map[string]*activitySnapshot),
	}
}

func (t *ActivityTracker) Hydrate(_ context.Context, sessions []Session, managed map[string]struct{}, windowActivity map[string]int64) error {
	if len(sessions) == 0 || len(managed) == 0 {
		return nil
	}

	now := t.now().UTC()

	t.mu.Lock()
	defer t.mu.Unlock()

	activeManaged := make(map[string]struct{}, len(managed))
	for i := range sessions {
		session := &sessions[i]
		if _, ok := managed[session.Name]; !ok {
			continue
		}
		activeManaged[session.Name] = struct{}{}

		state := t.ensureStateLocked(session.Name)
		activityUnix := latestActivityUnix(session.ActivityUnix, windowActivity[session.Name])
		if activityUnix > 0 && activityUnix != state.LastActivityUnix {
			state.LastActivityUnix = activityUnix
			state.LastActiveAt = unixToUTC(activityUnix)
		}

		session.LastVisualAt = formatActivityTime(state.LastActiveAt)
		session.LastMeaningfulAt = formatActivityTime(state.LastActiveAt)
		session.ActivityStatus, session.ActivityDetail = classifyActivity(now, *session, state)
	}

	for sessionName := range t.states {
		if _, ok := activeManaged[sessionName]; ok {
			continue
		}
		delete(t.states, sessionName)
	}

	return nil
}

func latestActivityUnix(values ...int64) int64 {
	var latest int64
	for _, value := range values {
		if value > latest {
			latest = value
		}
	}
	return latest
}

func classifyActivity(now time.Time, session Session, state *activitySnapshot) (string, string) {
	if !state.LastActiveAt.IsZero() && now.Sub(state.LastActiveAt) <= activityWindow {
		return ActivityStatusActive, "recent-activity"
	}
	return ActivityStatusInactive, "idle"
}

func (t *ActivityTracker) ensureStateLocked(sessionName string) *activitySnapshot {
	if snapshot, ok := t.states[sessionName]; ok {
		return snapshot
	}
	snapshot := &activitySnapshot{}
	t.states[sessionName] = snapshot
	return snapshot
}

func unixToUTC(value int64) time.Time {
	if value <= 0 {
		return time.Time{}
	}
	return time.Unix(value, 0).UTC()
}

func formatActivityTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}
