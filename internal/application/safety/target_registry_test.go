package safety

import (
	"path/filepath"
	"slices"
	"testing"
)

func mark(t *testing.T, registry *TargetRegistry, targets ...string) {
	t.Helper()
	for _, target := range targets {
		if err := registry.Mark(target); err != nil {
			t.Fatalf("Mark(%q) returned error: %v", target, err)
		}
	}
}

func assertTracked(t *testing.T, registry *TargetRegistry, want ...string) {
	t.Helper()
	got, err := registry.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("expected tracked targets %q, got %q", want, got)
	}
}

func TestTargetRegistry_MarkSnapshotForget(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "targets")
	registry := NewTargetRegistry(dir)
	assertTracked(t, registry)

	mark(t, registry, "db", "api", " api ", "")
	assertTracked(t, registry, "api", "db")

	// A later process sees the same targets.
	later := NewTargetRegistry(dir)
	assertTracked(t, later, "api", "db")

	for range 2 {
		if err := later.Forget("api"); err != nil {
			t.Fatalf("Forget returned error: %v", err)
		}
	}
	assertTracked(t, registry, "db")
}

func TestTargetRegistry_StaysInsideDirectory(t *testing.T) {
	parent := t.TempDir()
	registry := NewTargetRegistry(filepath.Join(parent, "targets"))

	mark(t, registry, "../escape")
	assertTracked(t, registry, "../escape")

	entries, err := filepath.Glob(filepath.Join(parent, "*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected only the registry directory, got %v (%v)", entries, err)
	}
}
