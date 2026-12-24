package docker

import (
	"context"
	"fmt"
	"strings"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	domainfault "github.com/lekhanpro/chaos-dock/internal/domain/fault"
)

type Runtime struct {
	client *client.Client
}

type ContainerSummary struct {
	ID     string
	Name   string
	Image  string
	Status string
}

func NewRuntimeFromEnv() (*Runtime, error) {
	c, err := client.New(client.FromEnv)
	if err != nil {
		return nil, fmt.Errorf("create docker client: %w", err)
	}

	return &Runtime{client: c}, nil
}

func (r *Runtime) Close() error {
	if r == nil || r.client == nil {
		return nil
	}

	return r.client.Close()
}

func (r *Runtime) ContainerPID(ctx context.Context, containerID string) (int, error) {
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return 0, fmt.Errorf("container id is required")
	}
	if r == nil || r.client == nil {
		return 0, fmt.Errorf("docker runtime client is not initialized")
	}

	res, err := r.client.ContainerInspect(ctx, containerID, client.ContainerInspectOptions{})
	if err != nil {
		return 0, fmt.Errorf("inspect container %q: %w", containerID, classify(err))
	}
	state := res.Container.State
	// Docker reports a container waiting for its restart policy as running, without a PID.
	if state == nil || !state.Running || (state.Restarting && state.Pid == 0) {
		return 0, fmt.Errorf("%w: %q", domainfault.ErrContainerNotRunning, containerID)
	}
	if state.Pid <= 0 {
		return 0, fmt.Errorf("container %q has invalid pid %d", containerID, state.Pid)
	}

	return state.Pid, nil
}

func (r *Runtime) ListRunningContainers(ctx context.Context) ([]ContainerSummary, error) {
	if r == nil || r.client == nil {
		return nil, fmt.Errorf("docker runtime client is not initialized")
	}

	list, err := r.client.ContainerList(ctx, client.ContainerListOptions{
		Filters: make(client.Filters).Add("status", "running"),
	})
	if err != nil {
		return nil, fmt.Errorf("list running containers: %w", err)
	}

	out := make([]ContainerSummary, 0, len(list.Items))
	for _, c := range list.Items {
		name := ""
		for _, n := range c.Names {
			name = strings.TrimPrefix(strings.TrimSpace(n), "/")
			if name != "" {
				break
			}
		}
		if name == "" {
			name = c.ID
		}

		out = append(out, ContainerSummary{
			ID:     c.ID,
			Name:   name,
			Image:  c.Image,
			Status: c.Status,
		})
	}

	return out, nil
}

func (r *Runtime) Restart(ctx context.Context, containerID string) error {
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return fmt.Errorf("container id is required")
	}
	if r == nil || r.client == nil {
		return fmt.Errorf("docker runtime client is not initialized")
	}

	if _, err := r.client.ContainerRestart(ctx, containerID, client.ContainerRestartOptions{}); err != nil {
		return fmt.Errorf("restart container %q: %w", containerID, classify(err))
	}

	return nil
}

func (r *Runtime) Kill(ctx context.Context, containerID string, signal string) error {
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return fmt.Errorf("container id is required")
	}
	if r == nil || r.client == nil {
		return fmt.Errorf("docker runtime client is not initialized")
	}

	if _, err := r.client.ContainerKill(ctx, containerID, client.ContainerKillOptions{Signal: signal}); err != nil {
		return fmt.Errorf("kill container %q with signal %q: %w", containerID, signal, classify(err))
	}

	return nil
}

// classify maps Docker API errors the application layer acts on to domain errors.
func classify(err error) error {
	if errdefs.IsNotFound(err) {
		return fmt.Errorf("%w: %v", domainfault.ErrContainerNotFound, err)
	}
	return err
}
