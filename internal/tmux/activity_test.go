package tmux

import (
	"context"
	"testing"
	"time"
)

func TestClassifyActivity(t *testing.T) {
	now := time.Date(2026, 4, 24, 5, 0, 0, 0, time.UTC)

	status, detail := classifyActivity(now, Session{}, &activitySnapshot{LastActiveAt: now.Add(-5 * time.Second)})
	if status != ActivityStatusActive || detail != "recent-activity" {
		t.Fatalf("expected active/recent-activity, got %s/%s", status, detail)
	}

	status, detail = classifyActivity(now, Session{AttachedCount: 1}, &activitySnapshot{})
	if status != ActivityStatusInactive || detail != "idle" {
		t.Fatalf("expected inactive/idle, got %s/%s", status, detail)
	}

	status, detail = classifyActivity(now, Session{}, &activitySnapshot{LastActiveAt: now.Add(-11 * time.Second)})
	if status != ActivityStatusInactive || detail != "idle" {
		t.Fatalf("expected inactive/idle, got %s/%s", status, detail)
	}
}

func TestHydrateUsesTmuxActivityTimestampWithoutPaneSampling(t *testing.T) {
	tracker := NewActivityTracker("tmux")
	tracker.now = func() time.Time {
		return time.Date(2026, 4, 24, 5, 0, 10, 0, time.UTC)
	}

	sessions := []Session{{
		Name:          "TEST1",
		AttachedCount: 1,
		ActivityUnix:  time.Date(2026, 4, 24, 5, 0, 5, 0, time.UTC).Unix(),
	}}

	if err := tracker.Hydrate(context.Background(), sessions, map[string]struct{}{"TEST1": {}}, nil); err != nil {
		t.Fatalf("Hydrate returned error: %v", err)
	}
	if sessions[0].ActivityStatus != ActivityStatusActive || sessions[0].ActivityDetail != "recent-activity" {
		t.Fatalf("expected active/recent-activity, got %s/%s", sessions[0].ActivityStatus, sessions[0].ActivityDetail)
	}
	if sessions[0].LastMeaningfulAt == "" {
		t.Fatal("expected last activity time to be recorded")
	}
}

func TestHydrateUsesLatestWindowActivityWhenSessionTimestampStalls(t *testing.T) {
	tracker := NewActivityTracker("tmux")
	tracker.now = func() time.Time {
		return time.Date(2026, 4, 24, 5, 0, 10, 0, time.UTC)
	}

	sessions := []Session{{
		Name:         "TEST1",
		ActivityUnix: time.Date(2026, 4, 24, 5, 0, 0, 0, time.UTC).Unix(),
	}}
	windowActivity := map[string]int64{
		"TEST1": time.Date(2026, 4, 24, 5, 0, 8, 0, time.UTC).Unix(),
	}

	if err := tracker.Hydrate(context.Background(), sessions, map[string]struct{}{"TEST1": {}}, windowActivity); err != nil {
		t.Fatalf("Hydrate returned error: %v", err)
	}
	if sessions[0].ActivityStatus != ActivityStatusActive || sessions[0].ActivityDetail != "recent-activity" {
		t.Fatalf("expected active/recent-activity, got %s/%s", sessions[0].ActivityStatus, sessions[0].ActivityDetail)
	}
	if sessions[0].LastMeaningfulAt != "2026-04-24T05:00:08Z" {
		t.Fatalf("expected latest window activity timestamp, got %q", sessions[0].LastMeaningfulAt)
	}
}
