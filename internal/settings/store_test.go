package settings

import (
	"path/filepath"
	"testing"
)

func TestStoreUsesDefaultsUntilSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	store, err := NewStore(path, Data{SessionStartDir: "/Users/test/Dev"})
	if err != nil {
		t.Fatalf("NewStore returned error: %v", err)
	}

	if got := store.Snapshot().SessionStartDir; got != "/Users/test/Dev" {
		t.Fatalf("SessionStartDir = %q, want %q", got, "/Users/test/Dev")
	}
}

func TestStorePersistsSavedSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	store, err := NewStore(path, Data{})
	if err != nil {
		t.Fatalf("NewStore returned error: %v", err)
	}

	if err := store.Save(Data{SessionStartDir: " /tmp/dev "}); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	reloaded, err := NewStore(path, Data{})
	if err != nil {
		t.Fatalf("reload NewStore returned error: %v", err)
	}
	if got := reloaded.Snapshot().SessionStartDir; got != "/tmp/dev" {
		t.Fatalf("reloaded SessionStartDir = %q, want %q", got, "/tmp/dev")
	}
}
