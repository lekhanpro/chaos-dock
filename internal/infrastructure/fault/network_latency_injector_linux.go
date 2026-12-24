//go:build linux

package fault

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	domainfault "github.com/lekhanpro/chaos-dock/internal/domain/fault"
)

const (
	defaultInterfaceName = "eth0"
	defaultNsenterBinary = "nsenter"
	defaultCommandTTL    = 10 * time.Second
)

// errNoQdisc means there was no netem qdisc (or no interface) to delete.
var errNoQdisc = errors.New("no qdisc to remove")

type PIDResolver interface {
	ContainerPID(ctx context.Context, containerID string) (int, error)
}

type NetworkLatencyInjector struct {
	pidResolver    PIDResolver
	interfaceName  string
	nsenterBinary  string
	commandTimeout time.Duration
}

func NewNetworkLatencyInjector(pidResolver PIDResolver) *NetworkLatencyInjector {
	return &NetworkLatencyInjector{
		pidResolver:    pidResolver,
		interfaceName:  defaultInterfaceName,
		nsenterBinary:  defaultNsenterBinary,
		commandTimeout: defaultCommandTTL,
	}
}

func (n *NetworkLatencyInjector) InjectNetworkLatency(ctx context.Context, containerID string, delay time.Duration) error {
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return domainfault.ErrInvalidContainerID
	}
	if delay < time.Microsecond {
		return domainfault.ErrInvalidLatencyDuration
	}
	if n.pidResolver == nil {
		return fmt.Errorf("pid resolver is required")
	}

	pid, err := n.pidResolver.ContainerPID(ctx, containerID)
	if err != nil {
		return fmt.Errorf("resolve pid for container %q: %w", containerID, err)
	}

	if sharesOwnNetwork(pid) {
		return fmt.Errorf("inject latency into container %q: %w", containerID, domainfault.ErrHostNetwork)
	}

	// tc accepts one number and one unit, so Go's "1m30s" and "500µs" are not valid.
	tcDelay := strconv.FormatInt(delay.Microseconds(), 10) + "us"
	args := []string{"qdisc", "replace", "dev", n.interfaceName, "root", "netem", "delay", tcDelay}
	if err := n.runTC(ctx, pid, args); err != nil {
		return fmt.Errorf("inject latency into container %q: %w", containerID, err)
	}

	return nil
}

func (n *NetworkLatencyInjector) RevertNetworkLatency(ctx context.Context, containerID string) error {
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return domainfault.ErrInvalidContainerID
	}
	if n.pidResolver == nil {
		return fmt.Errorf("pid resolver is required")
	}

	pid, err := n.pidResolver.ContainerPID(ctx, containerID)
	if errors.Is(err, domainfault.ErrContainerNotRunning) {
		// The network namespace, and any qdisc in it, went away with the container.
		return nil
	}
	if err != nil {
		return fmt.Errorf("resolve pid for container %q: %w", containerID, err)
	}

	if sharesOwnNetwork(pid) {
		// Latency is never injected here, and the host's own qdisc must stay.
		return nil
	}

	args := []string{"qdisc", "del", "dev", n.interfaceName, "root"}
	err = n.runTC(ctx, pid, args)
	if err != nil && !errors.Is(err, errNoQdisc) {
		return fmt.Errorf("revert latency in container %q: %w", containerID, err)
	}

	return nil
}

func (n *NetworkLatencyInjector) runTC(ctx context.Context, pid int, tcArgs []string) error {
	callCtx, cancel := context.WithTimeout(ctx, n.commandTimeout)
	defer cancel()

	// Only the network namespace is entered, so tc comes from the host and the
	// target image does not need iproute2.
	nsenterArgs := []string{
		"--target", strconv.Itoa(pid),
		"--net",
		"--",
		"tc",
	}
	nsenterArgs = append(nsenterArgs, tcArgs...)

	cmd := exec.CommandContext(callCtx, n.nsenterBinary, nsenterArgs...)
	cmd.Env = append(os.Environ(), "LC_ALL=C") // the messages are matched below

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return nil
	}

	if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w: %s", domainfault.ErrCommandTimeout, strings.TrimSpace(stderr.String()))
	}

	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w: binary %q not found on host", domainfault.ErrNamespaceToolMissing, n.nsenterBinary)
	}

	output := strings.TrimSpace(stderr.String())
	combined := strings.ToLower(output + " " + err.Error())
	switch {
	case strings.Contains(combined, "failed to execute tc"):
		return fmt.Errorf("%w: %s", domainfault.ErrIPRoute2Missing, output)
	case strings.Contains(combined, "handle of zero"),
		strings.Contains(combined, "cannot find device"),
		strings.Contains(combined, "rtnetlink answers: no such file or directory"):
		return fmt.Errorf("%w: %w: %s", domainfault.ErrTCCommandFailed, errNoQdisc, output)
	case strings.Contains(combined, "no such file or directory"):
		return fmt.Errorf("%w: %s", domainfault.ErrNetworkNamespaceUnavailable, output)
	case strings.Contains(combined, "operation not permitted"),
		strings.Contains(combined, "permission denied"):
		return fmt.Errorf("%w: %s", domainfault.ErrInsufficientPrivileges, output)
	default:
		return fmt.Errorf("%w: %v: %s", domainfault.ErrTCCommandFailed, err, output)
	}
}

// sharesOwnNetwork reports whether pid runs in the same network namespace as
// chaos-dock, which is the case for containers started with --network host.
func sharesOwnNetwork(pid int) bool {
	own, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		return false
	}
	target, err := os.Readlink(fmt.Sprintf("/proc/%d/ns/net", pid))
	return err == nil && target == own
}
