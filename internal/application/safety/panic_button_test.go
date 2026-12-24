package safety

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lekhanpro/chaos-dock/internal/domain/fault"
)

type mockInjector struct {
	reverted []string
	err      error
}

func (m *mockInjector) InjectNetworkLatency(_ context.Context, _ string, _ time.Duration) error {
	return nil
}

func (m *mockInjector) RevertNetworkLatency(_ context.Context, containerID string) error {
	m.reverted = append(m.reverted, containerID)
	return m.err
}

type mockRestarter struct {
	restarted []string
	errs      map[string]error
}

func (m *mockRestarter) Restart(_ context.Context, containerID string) error {
	m.restarted = append(m.restarted, containerID)
	return m.errs[containerID]
}

func TestPanicButton_TriggerAllUsesRegistry(t *testing.T) {
	registry := NewTargetRegistry(t.TempDir())
	mark(t, registry, "db", "api")

	injector := &mockInjector{}
	restarter := &mockRestarter{}

	button := &PanicButton{
		Injector:  injector,
		Restarter: restarter,
		Registry:  registry,
	}

	if err := button.TriggerAll(context.Background()); err != nil {
		t.Fatalf("TriggerAll returned error: %v", err)
	}
	if len(injector.reverted) != 2 {
		t.Fatalf("expected 2 revert calls, got %d", len(injector.reverted))
	}
	if len(restarter.restarted) != 2 {
		t.Fatalf("expected 2 restart calls, got %d", len(restarter.restarted))
	}
	assertTracked(t, registry)
}

func TestPanicButton_NothingToRollBack(t *testing.T) {
	button := &PanicButton{Registry: NewTargetRegistry(t.TempDir())}

	if err := button.TriggerAll(context.Background()); !errors.Is(err, ErrNoTargets) {
		t.Fatalf("expected ErrNoTargets, got %v", err)
	}
}

func TestPanicButton_KeepsTargetsThatStillNeedRollback(t *testing.T) {
	registry := NewTargetRegistry(t.TempDir())
	mark(t, registry, "api", "db", "removed", "redis")

	button := &PanicButton{
		Injector: &mockInjector{},
		Restarter: &mockRestarter{errs: map[string]error{
			"db":      errors.New("docker failure"),
			"removed": fault.ErrContainerNotFound,
		}},
		Registry: registry,
	}

	if err := button.Trigger(context.Background(), []string{"api", "db", "removed"}); err == nil {
		t.Fatal("expected the restart failures to be reported")
	}
	assertTracked(t, registry, "db", "redis")
}

func TestPanicButton_UnsupportedPlatformStillRestarts(t *testing.T) {
	restarter := &mockRestarter{}
	button := &PanicButton{
		Injector:  &mockInjector{err: fault.ErrUnsupportedPlatform},
		Restarter: restarter,
	}

	if err := button.Trigger(context.Background(), []string{"api"}); err != nil {
		t.Fatalf("Trigger returned error: %v", err)
	}
	if len(restarter.restarted) != 1 {
		t.Fatalf("expected 1 restart, got %d", len(restarter.restarted))
	}
}
