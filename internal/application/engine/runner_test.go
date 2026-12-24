package engine

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	domainconfig "github.com/lekhanpro/chaos-dock/internal/domain/config"
	"github.com/lekhanpro/chaos-dock/internal/domain/fault"
)

type stubTracker struct {
	marked []string
	err    error
}

func (s *stubTracker) Mark(containerID string) error {
	s.marked = append(s.marked, containerID)
	return s.err
}

type stubInjector struct {
	err error
}

func (s stubInjector) InjectNetworkLatency(context.Context, string, time.Duration) error {
	time.Sleep(2 * time.Millisecond)
	return s.err
}

func (s stubInjector) RevertNetworkLatency(context.Context, string) error { return nil }

func latencyExperiment() domainconfig.Experiment {
	return domainconfig.Experiment{
		Name:            "api-latency",
		TargetContainer: "api",
		Enabled:         true,
		Fault:           domainconfig.Fault{Type: "network-latency", Delay: "100ms"},
		Schedule:        domainconfig.Schedule{Every: "1ms"},
	}
}

func TestExecuteExperiment_RecordsDuration(t *testing.T) {
	runner := &Runner{Injector: stubInjector{}}

	res := runner.ExecuteExperiment(context.Background(), latencyExperiment())
	if res.Err != nil {
		t.Fatalf("ExecuteExperiment returned error: %v", res.Err)
	}
	if res.Duration() <= 0 {
		t.Fatalf("expected a positive duration, got %s", res.Duration())
	}
}

func TestExecuteExperiment_TracksTargets(t *testing.T) {
	tests := []struct {
		name       string
		faultErr   error
		wantMarked bool
	}{
		{"applied", nil, true},
		{"timed out, may be applied", fmt.Errorf("wrapped: %w", fault.ErrCommandTimeout), true},
		{"not applied", fault.ErrInsufficientPrivileges, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tracker := &stubTracker{}
			runner := &Runner{Injector: stubInjector{err: tt.faultErr}, Tracker: tracker}

			res := runner.ExecuteExperiment(context.Background(), latencyExperiment())
			if !errors.Is(res.Err, tt.faultErr) {
				t.Fatalf("expected error %v, got %v", tt.faultErr, res.Err)
			}
			if marked := len(tracker.marked) == 1; marked != tt.wantMarked {
				t.Fatalf("expected marked=%v, got %v", tt.wantMarked, tracker.marked)
			}
		})
	}
}

func TestExecuteExperiment_ReportsTrackingFailure(t *testing.T) {
	runner := &Runner{Injector: stubInjector{}, Tracker: &stubTracker{err: errors.New("disk full")}}

	if res := runner.ExecuteExperiment(context.Background(), latencyExperiment()); res.Err == nil {
		t.Fatal("expected an error when the target cannot be recorded for rollback")
	}
}

func TestExecuteExperiment_CanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tracker := &stubTracker{}
	runner := &Runner{Injector: stubInjector{}, Tracker: tracker}

	res := runner.ExecuteExperiment(ctx, latencyExperiment())
	if !errors.Is(res.Err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", res.Err)
	}
	if len(tracker.marked) != 0 {
		t.Fatalf("expected nothing to be tracked, got %v", tracker.marked)
	}
}

func TestRunScheduled_RepeatsUntilCanceled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var runs atomic.Int32
	runner := &Runner{Injector: stubInjector{}}
	cfg := domainconfig.ChaosConfig{Experiments: []domainconfig.Experiment{latencyExperiment()}}

	err := runner.RunScheduled(ctx, cfg, func(ExperimentResult) {
		if runs.Add(1) == 3 {
			cancel()
		}
	})
	if err != nil {
		t.Fatalf("RunScheduled returned error: %v", err)
	}
	if got := runs.Load(); got < 3 {
		t.Fatalf("expected at least 3 runs, got %d", got)
	}
}
