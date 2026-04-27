package app

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"persistttyd/internal/settings"
	"persistttyd/internal/tmux"
)

func TestSessionNameFromPath(t *testing.T) {
	tests := []struct {
		path string
		want string
		ok   bool
	}{
		{"/terminal/dev/", "dev", true},
		{"/terminal/dev%2Fmain/", "dev/main", true},
		{"/terminal/", "", false},
		{"/api/sessions", "", false},
	}

	for _, tc := range tests {
		got, ok := sessionNameFromPath(tc.path)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("sessionNameFromPath(%q) = (%q, %v), want (%q, %v)", tc.path, got, ok, tc.want, tc.ok)
		}
	}
}

func TestDefaultSessionStartDirUsesExistingHomeDev(t *testing.T) {
	homeDir := t.TempDir()
	devDir := filepath.Join(homeDir, "Dev")
	if err := os.Mkdir(devDir, 0o755); err != nil {
		t.Fatalf("mkdir Dev: %v", err)
	}

	oldHome := os.Getenv("HOME")
	t.Cleanup(func() {
		_ = os.Setenv("HOME", oldHome)
	})
	if err := os.Setenv("HOME", homeDir); err != nil {
		t.Fatalf("set HOME: %v", err)
	}

	if got := defaultSessionStartDir(); got != devDir {
		t.Fatalf("defaultSessionStartDir() = %q, want %q", got, devDir)
	}
}

func TestLoadConfigFromEnvUsesSessionStartDirOverride(t *testing.T) {
	t.Setenv("PERSISTTTYD_HOST", "")
	t.Setenv("PERSISTTTYD_PORT", "")
	t.Setenv("PERSISTTTYD_MANAGED_FILE", "")
	t.Setenv("TMUX_BIN", "")
	t.Setenv("TTYD_BIN", "")
	t.Setenv("PERSISTTTYD_SESSION_DIR", " /tmp/dev-home ")

	config := LoadConfigFromEnv()
	if config.SessionStartDir != "/tmp/dev-home" {
		t.Fatalf("SessionStartDir = %q, want %q", config.SessionStartDir, "/tmp/dev-home")
	}
}

func TestLoadConfigFromEnvUsesWildcardHostByDefault(t *testing.T) {
	t.Setenv("PERSISTTTYD_HOST", "")

	config := LoadConfigFromEnv()
	if config.Host != "0.0.0.0" {
		t.Fatalf("Host = %q, want %q", config.Host, "0.0.0.0")
	}
}

func TestResolveSessionStartDirExpandsHomeShortcut(t *testing.T) {
	homeDir := t.TempDir()

	oldHome := os.Getenv("HOME")
	t.Cleanup(func() {
		_ = os.Setenv("HOME", oldHome)
	})
	if err := os.Setenv("HOME", homeDir); err != nil {
		t.Fatalf("set HOME: %v", err)
	}

	got := resolveSessionStartDir("~/Dev")
	want := filepath.Join(homeDir, "Dev")
	if got != want {
		t.Fatalf("resolveSessionStartDir(~/Dev) = %q, want %q", got, want)
	}
}

func TestValidateSessionStartDirRejectsMissingDirectory(t *testing.T) {
	_, err := validateSessionStartDir(filepath.Join(t.TempDir(), "missing"))
	if err == nil {
		t.Fatal("expected validateSessionStartDir to reject missing directory")
	}
}

func TestHandleUpdateSettingsPersistsSessionStartDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Dev")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir Dev: %v", err)
	}

	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	settingsStore, err := settings.NewStore(settingsPath, settings.Data{})
	if err != nil {
		t.Fatalf("NewStore returned error: %v", err)
	}

	server := &Server{
		logger:        log.New(os.Stdout, "", 0),
		tmuxService:   tmux.NewService("tmux", ""),
		settingsStore: settingsStore,
	}

	body, err := json.Marshal(updateSettingsRequest{SessionStartDir: dir})
	if err != nil {
		t.Fatalf("Marshal returned error: %v", err)
	}

	req := httptest.NewRequest(http.MethodPut, "/api/settings", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	server.handleUpdateSettings(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if got := server.tmuxService.SessionStartDir(); got != dir {
		t.Fatalf("tmux SessionStartDir = %q, want %q", got, dir)
	}
	if got := settingsStore.Snapshot().SessionStartDir; got != dir {
		t.Fatalf("stored SessionStartDir = %q, want %q", got, dir)
	}
}
