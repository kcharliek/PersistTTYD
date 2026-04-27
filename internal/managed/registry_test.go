package managed

import (
	"path/filepath"
	"testing"
)

func TestRegistryAddRemoveAndReload(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "managed.json")
	registry, err := NewRegistry(path)
	if err != nil {
		t.Fatalf("NewRegistry returned error: %v", err)
	}

	if err := registry.Add("alpha"); err != nil {
		t.Fatalf("Add returned error: %v", err)
	}
	if err := registry.Add("beta"); err != nil {
		t.Fatalf("Add returned error: %v", err)
	}
	if !registry.Has("alpha") || !registry.Has("beta") {
		t.Fatal("expected registry to contain saved names")
	}

	reloaded, err := NewRegistry(path)
	if err != nil {
		t.Fatalf("NewRegistry reload returned error: %v", err)
	}
	if !reloaded.Has("alpha") || !reloaded.Has("beta") {
		t.Fatal("expected reloaded registry to contain saved names")
	}

	if err := reloaded.Remove("alpha"); err != nil {
		t.Fatalf("Remove returned error: %v", err)
	}
	if reloaded.Has("alpha") {
		t.Fatal("expected alpha to be removed")
	}
}

func TestRegistryPruneMissing(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "managed.json")
	registry, err := NewRegistry(path)
	if err != nil {
		t.Fatalf("NewRegistry returned error: %v", err)
	}
	_ = registry.Add("alpha")
	_ = registry.Add("beta")

	if err := registry.PruneMissing(map[string]struct{}{"beta": {}}); err != nil {
		t.Fatalf("PruneMissing returned error: %v", err)
	}
	if registry.Has("alpha") {
		t.Fatal("expected alpha to be pruned")
	}
	if !registry.Has("beta") {
		t.Fatal("expected beta to remain")
	}
}
