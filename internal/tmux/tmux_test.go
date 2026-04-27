package tmux

import (
	"strings"
	"testing"
)

func TestParseSessions(t *testing.T) {
	output := "dev\t1\t3\tThu Apr 24 08:00:00 2026\t1777005000\nops\t0\t1\tThu Apr 24 08:05:00 2026\t1777005300\n"

	sessions, err := ParseSessions(output)
	if err != nil {
		t.Fatalf("ParseSessions returned error: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(sessions))
	}
	if sessions[0].Name != "dev" || sessions[0].AttachedCount != 1 || sessions[0].WindowCount != 3 {
		t.Fatalf("unexpected first session: %+v", sessions[0])
	}
	if sessions[0].ActivityUnix != 1777005000 {
		t.Fatalf("unexpected first session activity: %+v", sessions[0])
	}
	if sessions[1].Name != "ops" || sessions[1].AttachedCount != 0 || sessions[1].WindowCount != 1 {
		t.Fatalf("unexpected second session: %+v", sessions[1])
	}
}

func TestParseSessionsRejectsMalformedLine(t *testing.T) {
	_, err := ParseSessions("broken-line")
	if err == nil {
		t.Fatal("expected error for malformed session line")
	}
}

func TestParseSessionsAllowsEmptyCreatedAt(t *testing.T) {
	output := "demo\t0\t1\t\t1777005000\n"

	sessions, err := ParseSessions(output)
	if err != nil {
		t.Fatalf("ParseSessions returned error: %v", err)
	}
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}
	if sessions[0].CreatedAt != "" {
		t.Fatalf("expected empty CreatedAt, got %q", sessions[0].CreatedAt)
	}
}

func TestValidateSessionName(t *testing.T) {
	valid := []string{"demo", "ops-1", "foo_bar", "worktree.main"}
	for _, name := range valid {
		if err := ValidateSessionName(name); err != nil {
			t.Fatalf("expected %q to be valid, got %v", name, err)
		}
	}

	invalid := []string{"", "  ", "bad name", "bad/name", "bad:name", strings.Repeat("a", 65)}
	for _, name := range invalid {
		if err := ValidateSessionName(name); err == nil {
			t.Fatalf("expected %q to be invalid", name)
		}
	}
}

func TestNewServiceKeepsSessionStartDir(t *testing.T) {
	svc := NewService("", "  /Users/test/Dev  ")
	if svc.Bin != "tmux" {
		t.Fatalf("expected default bin tmux, got %q", svc.Bin)
	}
	if svc.SessionStartDir() != "/Users/test/Dev" {
		t.Fatalf("expected trimmed session start dir, got %q", svc.SessionStartDir())
	}
}

func TestParseManagedWindowActivityTracksLatestManagedWindowOnly(t *testing.T) {
	managed := map[string]struct{}{
		"dev": {},
	}
	output := "dev\t1777005000\ndev\t1777005012\nops\t1777009999\n"

	activity, err := ParseManagedWindowActivity(output, managed)
	if err != nil {
		t.Fatalf("ParseManagedWindowActivity returned error: %v", err)
	}
	if len(activity) != 1 {
		t.Fatalf("expected 1 managed session, got %d", len(activity))
	}
	if activity["dev"] != 1777005012 {
		t.Fatalf("expected latest dev window activity, got %d", activity["dev"])
	}
}

func TestParseManagedWindowActivityRejectsMalformedLine(t *testing.T) {
	_, err := ParseManagedWindowActivity("broken-line", map[string]struct{}{"dev": {}})
	if err == nil {
		t.Fatal("expected error for malformed window line")
	}
}
