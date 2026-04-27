package app

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"persistttyd/internal/managed"
	"persistttyd/internal/settings"
	"persistttyd/internal/tmux"
	"persistttyd/internal/ttyd"
)

//go:embed web/*
var webFS embed.FS

type Config struct {
	Host               string
	Port               string
	TmuxBin            string
	TtydBin            string
	ManagedSessionFile string
	SettingsFile       string
	SessionStartDir    string
}

type Server struct {
	config          Config
	logger          *log.Logger
	httpServer      *http.Server
	tmuxService     *tmux.Service
	ttydManager     *ttyd.Manager
	managedRegistry *managed.Registry
	settingsStore   *settings.Store
	indexHTML       []byte
	appJS           []byte
	stylesCSS       []byte
}

type createSessionRequest struct {
	Name string `json:"name"`
}

type updateSettingsRequest struct {
	SessionStartDir string `json:"sessionStartDir"`
}

func defaultSessionStartDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	devDir := filepath.Join(homeDir, "Dev")
	info, err := os.Stat(devDir)
	if err != nil || !info.IsDir() {
		return ""
	}

	return devDir
}

func resolveSessionStartDir(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}

	if value == "~" || strings.HasPrefix(value, "~/") {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return value
		}
		if value == "~" {
			return homeDir
		}
		return filepath.Join(homeDir, strings.TrimPrefix(value, "~/"))
	}

	return value
}

func LoadConfigFromEnv() Config {
	host := strings.TrimSpace(os.Getenv("PERSISTTTYD_HOST"))
	if host == "" {
		host = "0.0.0.0"
	}

	port := strings.TrimSpace(os.Getenv("PERSISTTTYD_PORT"))
	if port == "" {
		port = "8787"
	}

	managedSessionFile := strings.TrimSpace(os.Getenv("PERSISTTTYD_MANAGED_FILE"))
	if managedSessionFile == "" {
		managedSessionFile = filepath.Join(".tmp", "persistttyd-managed-sessions.json")
	}

	settingsFile := strings.TrimSpace(os.Getenv("PERSISTTTYD_SETTINGS_FILE"))
	if settingsFile == "" {
		settingsFile = filepath.Join(".tmp", "persistttyd-settings.json")
	}

	sessionStartDir := strings.TrimSpace(os.Getenv("PERSISTTTYD_SESSION_DIR"))
	if sessionStartDir == "" {
		sessionStartDir = defaultSessionStartDir()
	} else {
		sessionStartDir = resolveSessionStartDir(sessionStartDir)
	}

	return Config{
		Host:               host,
		Port:               port,
		TmuxBin:            strings.TrimSpace(os.Getenv("TMUX_BIN")),
		TtydBin:            strings.TrimSpace(os.Getenv("TTYD_BIN")),
		ManagedSessionFile: managedSessionFile,
		SettingsFile:       settingsFile,
		SessionStartDir:    sessionStartDir,
	}
}

func validateSessionStartDir(value string) (string, error) {
	value = resolveSessionStartDir(value)
	if value == "" {
		return "", nil
	}

	info, err := os.Stat(value)
	if err != nil {
		return "", fmt.Errorf("session start path does not exist: %s", value)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("session start path is not a directory: %s", value)
	}
	return value, nil
}

func NewServer(config Config, logger *log.Logger) (*Server, error) {
	if logger == nil {
		logger = log.New(os.Stdout, "persistttyd ", log.LstdFlags|log.Lmicroseconds)
	}

	uiFS, err := fs.Sub(webFS, "web")
	if err != nil {
		return nil, fmt.Errorf("open embedded web assets: %w", err)
	}

	indexBytes, err := fs.ReadFile(uiFS, "index.html")
	if err != nil {
		return nil, fmt.Errorf("read index.html: %w", err)
	}
	appBytes, err := fs.ReadFile(uiFS, "app.js")
	if err != nil {
		return nil, fmt.Errorf("read app.js: %w", err)
	}
	styleBytes, err := fs.ReadFile(uiFS, "styles.css")
	if err != nil {
		return nil, fmt.Errorf("read styles.css: %w", err)
	}

	managedRegistry, err := managed.NewRegistry(config.ManagedSessionFile)
	if err != nil {
		return nil, fmt.Errorf("init managed registry: %w", err)
	}

	settingsStore, err := settings.NewStore(config.SettingsFile, settings.Data{
		SessionStartDir: config.SessionStartDir,
	})
	if err != nil {
		return nil, fmt.Errorf("init settings store: %w", err)
	}

	tmuxService := tmux.NewService(config.TmuxBin, settingsStore.Snapshot().SessionStartDir)
	ttydManager := ttyd.NewManager(config.TtydBin, config.TmuxBin, tmuxService, logger)

	server := &Server{
		config:          config,
		logger:          logger,
		tmuxService:     tmuxService,
		ttydManager:     ttydManager,
		managedRegistry: managedRegistry,
		settingsStore:   settingsStore,
		indexHTML:       indexBytes,
		appJS:           appBytes,
		stylesCSS:       styleBytes,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", server.handleIndex)
	mux.HandleFunc("GET /app.js", server.handleAppJS)
	mux.HandleFunc("GET /styles.css", server.handleStyles)
	mux.HandleFunc("GET /healthz", server.handleHealth)
	mux.HandleFunc("GET /api/sessions", server.handleSessions)
	mux.HandleFunc("POST /api/sessions", server.handleCreateSession)
	mux.HandleFunc("GET /api/settings", server.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", server.handleUpdateSettings)
	mux.HandleFunc("DELETE /api/sessions/{name}", server.handleDeleteSession)
	mux.HandleFunc("GET /terminal/", server.handleTerminal)

	server.httpServer = &http.Server{
		Addr:              fmt.Sprintf("%s:%s", config.Host, config.Port),
		Handler:           server.loggingMiddleware(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	return server, nil
}

func (s *Server) Run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		s.logger.Printf("listening on http://%s", s.httpServer.Addr)
		err := s.httpServer.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.httpServer.Shutdown(shutdownCtx)
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(s.indexHTML)
}

func (s *Server) handleAppJS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	_, _ = w.Write(s.appJS)
}

func (s *Server) handleStyles(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	_, _ = w.Write(s.stylesCSS)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	sessions, err := s.tmuxService.ListSessions(ctx)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	active := make(map[string]struct{}, len(sessions))
	for i := range sessions {
		sessions[i].ConnectURL = "/terminal/" + url.PathEscape(sessions[i].Name) + "/"
		active[sessions[i].Name] = struct{}{}
	}

	if err := s.managedRegistry.PruneMissing(active); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	managedNames := make(map[string]struct{})
	for _, name := range s.managedRegistry.Snapshot() {
		managedNames[name] = struct{}{}
	}

	managedCount := 0
	for i := range sessions {
		_, sessions[i].Managed = managedNames[sessions[i].Name]
		if sessions[i].Managed {
			managedCount++
		}
	}

	if err := s.tmuxService.HydrateManagedActivity(ctx, sessions, managedNames); err != nil {
		s.logger.Printf("hydrate activity: %v", err)
	}

	s.ttydManager.StopMissing(active)

	showAll := queryBool(r.URL.Query().Get("all"))
	filtered := make([]tmux.Session, 0, len(sessions))
	for _, session := range sessions {
		if showAll || session.Managed {
			filtered = append(filtered, session)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sessions": filtered,
		"counts": map[string]int{
			"all":     len(sessions),
			"managed": managedCount,
		},
		"showing": ternary(showAll, "all", "managed"),
	})
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var req createSessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	name := strings.TrimSpace(req.Name)
	if err := s.tmuxService.CreateSession(ctx, name); err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "duplicate session") {
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	if err := s.managedRegistry.Add(name); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"message":    "session created",
		"name":       name,
		"connectUrl": "/terminal/" + url.PathEscape(name) + "/",
		"managed":    true,
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settingsStore.Snapshot())
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var req updateSettingsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}

	sessionStartDir, err := validateSessionStartDir(req.SessionStartDir)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	data := settings.Data{SessionStartDir: sessionStartDir}
	if err := s.settingsStore.Save(data); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	s.tmuxService.SetSessionStartDir(sessionStartDir)
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	sessionName := r.PathValue("name")
	if sessionName == "" {
		http.NotFound(w, r)
		return
	}

	decodedName, err := url.PathUnescape(sessionName)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid session name"})
		return
	}
	decodedName = strings.TrimSpace(decodedName)
	if !s.managedRegistry.Has(decodedName) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only PersistTTYD-managed sessions can be deleted here"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	exists, err := s.tmuxService.HasSession(ctx, decodedName)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if !exists {
		_ = s.managedRegistry.Remove(decodedName)
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "session not found"})
		return
	}

	s.ttydManager.StopSession(decodedName)
	if err := s.tmuxService.KillSession(ctx, decodedName); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if err := s.managedRegistry.Remove(decodedName); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "session deleted"})
}

func (s *Server) handleTerminal(w http.ResponseWriter, r *http.Request) {
	sessionName, ok := sessionNameFromPath(r.URL.EscapedPath())
	if !ok {
		http.NotFound(w, r)
		return
	}

	target, err := s.ttydManager.Ensure(r.Context(), sessionName)
	if err != nil {
		status := http.StatusBadGateway
		if strings.Contains(err.Error(), "does not exist") {
			status = http.StatusNotFound
		}
		http.Error(w, err.Error(), status)
		return
	}

	proxy := s.ttydManager.ProxyFor(target)
	proxy.ServeHTTP(w, r)
}

func sessionNameFromPath(path string) (string, bool) {
	if !strings.HasPrefix(path, "/terminal/") {
		return "", false
	}
	rest := strings.TrimPrefix(path, "/terminal/")
	rest = strings.TrimPrefix(rest, "/")
	if rest == "" {
		return "", false
	}
	segment := rest
	if idx := strings.Index(segment, "/"); idx >= 0 {
		segment = segment[:idx]
	}
	name, err := url.PathUnescape(segment)
	if err != nil || strings.TrimSpace(name) == "" {
		return "", false
	}
	return name, true
}

func queryBool(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func ternary[T any](condition bool, whenTrue, whenFalse T) T {
	if condition {
		return whenTrue
	}
	return whenFalse
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		s.logger.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(started))
	})
}
