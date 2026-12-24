package safety

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const targetFilePrefix = "target-"

// TargetRegistry records containers with injected faults on disk, one empty
// file per target, so that a later or concurrent -panic run can find them.
type TargetRegistry struct {
	dir string
}

func NewTargetRegistry(dir string) *TargetRegistry {
	return &TargetRegistry{dir: dir}
}

// DefaultRegistryDir returns the per-user directory shared by chaos-dock runs.
func DefaultRegistryDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("locate target registry: %w", err)
	}
	return filepath.Join(base, "chaos-dock", "targets"), nil
}

func (r *TargetRegistry) Mark(containerID string) error {
	id := strings.TrimSpace(containerID)
	if id == "" {
		return nil
	}

	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return fmt.Errorf("create target registry: %w", err)
	}
	if err := os.WriteFile(r.path(id), nil, 0o600); err != nil {
		return fmt.Errorf("track target %q: %w", id, err)
	}
	return nil
}

// Forget removes a target. Forgetting an unknown target is not an error.
func (r *TargetRegistry) Forget(containerID string) error {
	err := os.Remove(r.path(strings.TrimSpace(containerID)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("untrack target %q: %w", containerID, err)
	}
	return nil
}

// Snapshot returns the tracked targets in alphabetical order.
func (r *TargetRegistry) Snapshot() ([]string, error) {
	entries, err := os.ReadDir(r.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read target registry: %w", err)
	}

	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		escaped, ok := strings.CutPrefix(entry.Name(), targetFilePrefix)
		if !ok {
			continue
		}
		id, err := url.PathUnescape(escaped)
		if err != nil {
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (r *TargetRegistry) path(id string) string {
	return filepath.Join(r.dir, targetFilePrefix+url.PathEscape(id))
}
