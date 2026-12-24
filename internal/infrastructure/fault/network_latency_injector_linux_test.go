//go:build linux

package fault

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	domainfault "github.com/lekhanpro/chaos-dock/internal/domain/fault"
)

type stubPIDResolver struct {
	pid int
	err error
}

func (s stubPIDResolver) ContainerPID(context.Context, string) (int, error) {
	return s.pid, s.err
}

func TestNetworkLatencyInjector_LeavesHostNetworkAlone(t *testing.T) {
	// This process is in its own network namespace, like a --network host container.
	injector := NewNetworkLatencyInjector(stubPIDResolver{pid: os.Getpid()})
	injector.nsenterBinary = "/nonexistent/nsenter"

	if err := injector.InjectNetworkLatency(context.Background(), "api", time.Second); !errors.Is(err, domainfault.ErrHostNetwork) {
		t.Fatalf("inject: expected ErrHostNetwork, got %v", err)
	}
	if err := injector.RevertNetworkLatency(context.Background(), "api"); err != nil {
		t.Fatalf("revert: expected no error and no command, got %v", err)
	}
}

func TestNetworkLatencyInjector_RevertStoppedContainer(t *testing.T) {
	injector := NewNetworkLatencyInjector(stubPIDResolver{err: domainfault.ErrContainerNotRunning})

	if err := injector.RevertNetworkLatency(context.Background(), "db"); err != nil {
		t.Fatalf("expected no error for a stopped container, got %v", err)
	}
}

const namespaceTestEnv = "CHAOS_DOCK_NAMESPACE_TEST"

// TestNetworkLatencyInjector_Namespace runs the real nsenter and tc binaries.
// It re-executes itself inside an unprivileged user namespace, so it needs
// neither root nor Docker and cannot touch the host's network.
func TestNetworkLatencyInjector_Namespace(t *testing.T) {
	if os.Getenv(namespaceTestEnv) == "" {
		probe := "ip link add eth0 type dummy && tc qdisc add dev eth0 root netem delay 1ms"
		if out, err := exec.Command("unshare", "-Urn", "sh", "-c", probe).CombinedOutput(); err != nil {
			t.Skipf("user namespaces with tc netem are unavailable: %v: %s", err, out)
		}

		cmd := exec.Command("unshare", "-Urn", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), namespaceTestEnv+"=1")
		out, err := cmd.CombinedOutput()
		t.Logf("%s", out)
		if err != nil {
			t.Fatalf("namespace test failed: %v", err)
		}
		return
	}

	ctx := context.Background()
	pid := startNamespacedProcess(t)
	inNamespace(t, pid, "ip", "link", "add", "eth0", "type", "dummy")
	injector := NewNetworkLatencyInjector(stubPIDResolver{pid: pid})

	if err := injector.RevertNetworkLatency(ctx, "api"); err != nil {
		t.Errorf("reverting an untouched container should succeed, got %v", err)
	}

	for delay, want := range map[time.Duration]string{
		500 * time.Millisecond:  "delay 500ms",
		90 * time.Second:        "delay 90s",
		250 * time.Microsecond:  "delay 250us",
		1500 * time.Millisecond: "delay 1.5s",
	} {
		if err := injector.InjectNetworkLatency(ctx, "api", delay); err != nil {
			t.Errorf("inject %s: %v", delay, err)
			continue
		}
		if got := inNamespace(t, pid, "tc", "qdisc", "show", "dev", "eth0"); !strings.Contains(got, want) {
			t.Errorf("inject %s: expected %q in %q", delay, want, got)
		}
	}

	if err := injector.RevertNetworkLatency(ctx, "api"); err != nil {
		t.Errorf("revert: %v", err)
	}
	if got := inNamespace(t, pid, "tc", "qdisc", "show", "dev", "eth0"); strings.Contains(got, "netem") {
		t.Errorf("expected netem to be removed, got %q", got)
	}

	t.Run("missing tc is reported", func(t *testing.T) {
		nsenter, err := exec.LookPath("nsenter")
		if err != nil {
			t.Fatal(err)
		}
		injector := NewNetworkLatencyInjector(stubPIDResolver{pid: pid})
		injector.nsenterBinary = nsenter
		t.Setenv("PATH", t.TempDir())

		if err := injector.InjectNetworkLatency(ctx, "api", time.Second); !errors.Is(err, domainfault.ErrIPRoute2Missing) {
			t.Errorf("inject: expected ErrIPRoute2Missing, got %v", err)
		}
		if err := injector.RevertNetworkLatency(ctx, "api"); !errors.Is(err, domainfault.ErrIPRoute2Missing) {
			t.Errorf("revert: expected ErrIPRoute2Missing, got %v", err)
		}
	})
}

// startNamespacedProcess stands in for a container: a process that owns a
// separate network namespace.
func startNamespacedProcess(t *testing.T) int {
	t.Helper()

	cmd := exec.Command("unshare", "-n", "sh", "-c", "echo ready; exec sleep 60")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	if _, err := stdout.Read(make([]byte, 16)); err != nil {
		t.Fatalf("wait for namespaced process: %v", err)
	}

	return cmd.Process.Pid
}

func inNamespace(t *testing.T, pid int, args ...string) string {
	t.Helper()

	args = append([]string{"--target", strconv.Itoa(pid), "--net", "--"}, args...)
	out, err := exec.Command("nsenter", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("nsenter %v: %v: %s", args, err, out)
	}
	return string(out)
}
