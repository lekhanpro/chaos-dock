package safety

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/lekhanpro/chaos-dock/internal/domain/fault"
)

type ContainerRestarter interface {
	Restart(ctx context.Context, containerID string) error
}

// ErrNoTargets is returned instead of reporting a rollback that did nothing.
var ErrNoTargets = errors.New("no containers to roll back")

type PanicButton struct {
	Injector  fault.FaultInjector
	Restarter ContainerRestarter
	Registry  *TargetRegistry
}

func (p *PanicButton) TriggerAll(ctx context.Context) error {
	return p.Trigger(ctx, nil)
}

// Trigger attempts best-effort rollback of network faults and restarts targets.
// Without containerIDs it uses the tracked targets. Targets that could not be
// rolled back stay tracked, so the rollback can be repeated.
func (p *PanicButton) Trigger(ctx context.Context, containerIDs []string) error {
	containerIDs = normalizeTargets(containerIDs)
	if len(containerIDs) == 0 && p.Registry != nil {
		tracked, err := p.Registry.Snapshot()
		if err != nil {
			return err
		}
		containerIDs = tracked
	}
	if len(containerIDs) == 0 {
		return ErrNoTargets
	}

	var errs []error

	for _, id := range containerIDs {
		err := p.rollback(ctx, id)
		if err != nil {
			errs = append(errs, err)
		}

		// A removed container has nothing left to roll back.
		if p.Registry != nil && (err == nil || errors.Is(err, fault.ErrContainerNotFound)) {
			if err := p.Registry.Forget(id); err != nil {
				errs = append(errs, err)
			}
		}
	}

	return errors.Join(errs...)
}

func (p *PanicButton) rollback(ctx context.Context, id string) error {
	var errs []error

	if p.Injector != nil {
		// Where latency injection is unsupported there is none to revert.
		err := p.Injector.RevertNetworkLatency(ctx, id)
		if err != nil && !errors.Is(err, fault.ErrUnsupportedPlatform) {
			errs = append(errs, fmt.Errorf("revert latency on %s: %w", id, err))
		}
	}

	if p.Restarter != nil {
		if err := p.Restarter.Restart(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("restart %s: %w", id, err))
		}
	}

	return errors.Join(errs...)
}

func normalizeTargets(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))

	for _, raw := range in {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}

	return out
}
