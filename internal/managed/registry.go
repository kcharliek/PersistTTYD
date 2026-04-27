package managed

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type Registry struct {
	path  string
	mu    sync.Mutex
	names map[string]struct{}
}

func NewRegistry(path string) (*Registry, error) {
	registry := &Registry{
		path:  path,
		names: map[string]struct{}{},
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create registry dir: %w", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return registry, nil
		}
		return nil, fmt.Errorf("read registry: %w", err)
	}

	if len(data) == 0 {
		return registry, nil
	}

	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		return nil, fmt.Errorf("parse registry: %w", err)
	}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		registry.names[name] = struct{}{}
	}

	return registry, nil
}

func (r *Registry) Has(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.names[strings.TrimSpace(name)]
	return ok
}

func (r *Registry) Add(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	r.names[name] = struct{}{}
	return r.persistLocked()
}

func (r *Registry) Remove(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.names, strings.TrimSpace(name))
	return r.persistLocked()
}

func (r *Registry) Snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked()
}

func (r *Registry) PruneMissing(active map[string]struct{}) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	changed := false
	for name := range r.names {
		if _, ok := active[name]; ok {
			continue
		}
		delete(r.names, name)
		changed = true
	}
	if !changed {
		return nil
	}
	return r.persistLocked()
}

func (r *Registry) snapshotLocked() []string {
	names := make([]string, 0, len(r.names))
	for name := range r.names {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) persistLocked() error {
	payload, err := json.MarshalIndent(r.snapshotLocked(), "", "  ")
	if err != nil {
		return fmt.Errorf("marshal registry: %w", err)
	}

	tmpPath := r.path + ".tmp"
	if err := os.WriteFile(tmpPath, payload, 0o644); err != nil {
		return fmt.Errorf("write temp registry: %w", err)
	}
	if err := os.Rename(tmpPath, r.path); err != nil {
		return fmt.Errorf("replace registry: %w", err)
	}
	return nil
}
