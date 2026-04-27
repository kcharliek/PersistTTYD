package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Data struct {
	SessionStartDir string `json:"sessionStartDir"`
}

type Store struct {
	path string
	mu   sync.Mutex
	data Data
}

func NewStore(path string, defaults Data) (*Store, error) {
	store := &Store{
		path: path,
		data: sanitize(defaults),
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create settings dir: %w", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return store, nil
		}
		return nil, fmt.Errorf("read settings: %w", err)
	}
	if len(data) == 0 {
		return store, nil
	}

	var loaded Data
	if err := json.Unmarshal(data, &loaded); err != nil {
		return nil, fmt.Errorf("parse settings: %w", err)
	}
	store.data = sanitize(loaded)
	return store, nil
}

func (s *Store) Snapshot() Data {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data
}

func (s *Store) Save(data Data) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.data = sanitize(data)
	payload, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}

	tmpPath := s.path + ".tmp"
	if err := os.WriteFile(tmpPath, payload, 0o644); err != nil {
		return fmt.Errorf("write temp settings: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return fmt.Errorf("replace settings: %w", err)
	}
	return nil
}

func sanitize(data Data) Data {
	data.SessionStartDir = strings.TrimSpace(data.SessionStartDir)
	return data
}
