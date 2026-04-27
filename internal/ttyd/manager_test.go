package ttyd

import "testing"

func TestParseListeningPort(t *testing.T) {
	port, ok := ParseListeningPort("[2026/04/24 08:16:41:5481] N:  Listening on port: 54391")
	if !ok {
		t.Fatal("expected log line to contain a port")
	}
	if port != 54391 {
		t.Fatalf("expected port 54391, got %d", port)
	}
}

func TestBasePathForSession(t *testing.T) {
	path := BasePathForSession("dev/main")
	if path != "/terminal/dev%2Fmain" {
		t.Fatalf("unexpected base path: %s", path)
	}
}

func TestTrimWarmProcessesKeepsMostRecentFive(t *testing.T) {
	manager := &Manager{
		processes:        map[string]*ProcessInfo{},
		maxWarmProcesses: 5,
	}

	for _, name := range []string{"one", "two", "three", "four", "five", "six"} {
		manager.processes[name] = &ProcessInfo{SessionName: name}
		manager.touchSessionLocked(name)
	}

	manager.trimWarmProcessesLocked()

	if len(manager.processes) != 5 {
		t.Fatalf("expected 5 warm processes, got %d", len(manager.processes))
	}
	if _, ok := manager.processes["one"]; ok {
		t.Fatal("expected oldest session to be evicted")
	}
	for _, name := range []string{"two", "three", "four", "five", "six"} {
		if _, ok := manager.processes[name]; !ok {
			t.Fatalf("expected session %q to remain warm", name)
		}
	}
	if got, want := manager.recentSessions, []string{"two", "three", "four", "five", "six"}; len(got) != len(want) {
		t.Fatalf("unexpected recency length: got %v want %v", got, want)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("unexpected recency order: got %v want %v", got, want)
			}
		}
	}
}

func TestTouchSessionPromotesExistingSession(t *testing.T) {
	manager := &Manager{
		processes: map[string]*ProcessInfo{
			"one":   {SessionName: "one"},
			"two":   {SessionName: "two"},
			"three": {SessionName: "three"},
		},
		maxWarmProcesses: 3,
		recentSessions:   []string{"one", "two", "three"},
	}

	manager.touchSessionLocked("one")
	manager.processes["four"] = &ProcessInfo{SessionName: "four"}
	manager.touchSessionLocked("four")
	manager.trimWarmProcessesLocked()

	if _, ok := manager.processes["two"]; ok {
		t.Fatal("expected least recently used session to be evicted after promotion")
	}
	for _, name := range []string{"one", "three", "four"} {
		if _, ok := manager.processes[name]; !ok {
			t.Fatalf("expected session %q to remain warm", name)
		}
	}
}
