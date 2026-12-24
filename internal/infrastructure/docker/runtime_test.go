package docker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domainfault "github.com/lekhanpro/chaos-dock/internal/domain/fault"
)

// newTestRuntime points a Runtime at a stub Docker Engine API and returns the
// requests it receives as "METHOD path?query" with the API version removed.
func newTestRuntime(t *testing.T, responses map[string]string) (*Runtime, *[]string) {
	t.Helper()

	requests := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/_ping" {
			w.Header().Set("Api-Version", "1.47")
			return
		}

		path := strings.TrimPrefix(req.URL.Path, "/v1.47")
		entry := req.Method + " " + path
		if req.URL.RawQuery != "" {
			entry += "?" + req.URL.RawQuery
		}
		*requests = append(*requests, entry)

		w.Header().Set("Content-Type", "application/json")
		body, ok := responses[req.Method+" "+path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No such container"}`))
			return
		}
		if body == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	for _, name := range []string{"DOCKER_API_VERSION", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY"} {
		t.Setenv(name, "")
	}
	t.Setenv("DOCKER_HOST", strings.Replace(srv.URL, "http://", "tcp://", 1))

	runtime, err := NewRuntimeFromEnv()
	if err != nil {
		t.Fatalf("NewRuntimeFromEnv returned error: %v", err)
	}
	t.Cleanup(func() { _ = runtime.Close() })

	return runtime, requests
}

func TestRuntime_ContainerPID(t *testing.T) {
	runtime, _ := newTestRuntime(t, map[string]string{
		"GET /containers/api/json": `{"Id":"abc","State":{"Running":true,"Pid":4242}}`,
	})

	pid, err := runtime.ContainerPID(context.Background(), " api ")
	if err != nil {
		t.Fatalf("ContainerPID returned error: %v", err)
	}
	if pid != 4242 {
		t.Fatalf("expected pid 4242, got %d", pid)
	}

	if _, err := runtime.ContainerPID(context.Background(), "missing"); !errors.Is(err, domainfault.ErrContainerNotFound) {
		t.Fatalf("expected ErrContainerNotFound, got %v", err)
	}
}

func TestRuntime_ContainerPIDNotRunning(t *testing.T) {
	for name, state := range map[string]string{
		"stopped":                    `{"Running":false,"Pid":0}`,
		"waiting for restart policy": `{"Running":true,"Restarting":true,"Pid":0}`,
	} {
		t.Run(name, func(t *testing.T) {
			runtime, _ := newTestRuntime(t, map[string]string{
				"GET /containers/api/json": `{"Id":"abc","State":` + state + `}`,
			})

			if _, err := runtime.ContainerPID(context.Background(), "api"); !errors.Is(err, domainfault.ErrContainerNotRunning) {
				t.Fatalf("expected ErrContainerNotRunning, got %v", err)
			}
		})
	}
}

func TestRuntime_ListRunningContainers(t *testing.T) {
	runtime, requests := newTestRuntime(t, map[string]string{
		"GET /containers/json": `[
			{"Id":"abc","Names":["/api"],"Image":"nginx","Status":"Up 2 minutes"},
			{"Id":"def","Names":[],"Image":"redis","Status":"Up 1 minute"}
		]`,
	})

	containers, err := runtime.ListRunningContainers(context.Background())
	if err != nil {
		t.Fatalf("ListRunningContainers returned error: %v", err)
	}
	if len(containers) != 2 {
		t.Fatalf("expected 2 containers, got %d", len(containers))
	}
	if want := (ContainerSummary{ID: "abc", Name: "api", Image: "nginx", Status: "Up 2 minutes"}); containers[0] != want {
		t.Fatalf("unexpected summary: %#v", containers[0])
	}
	if containers[1].Name != "def" {
		t.Fatalf("expected unnamed container to fall back to its ID, got %q", containers[1].Name)
	}
	if got := (*requests)[0]; !strings.Contains(got, "running") {
		t.Fatalf("expected a status=running filter, got request %q", got)
	}
}

func TestRuntime_KillAndRestart(t *testing.T) {
	runtime, requests := newTestRuntime(t, map[string]string{
		"POST /containers/db/kill":    "",
		"POST /containers/db/restart": "",
	})

	if err := runtime.Kill(context.Background(), "db", "SIGTERM"); err != nil {
		t.Fatalf("Kill returned error: %v", err)
	}
	if err := runtime.Restart(context.Background(), "db"); err != nil {
		t.Fatalf("Restart returned error: %v", err)
	}

	want := "POST /containers/db/kill?signal=SIGTERM POST /containers/db/restart"
	if got := strings.Join(*requests, " "); got != want {
		t.Fatalf("unexpected requests:\n got %s\nwant %s", got, want)
	}

	if err := runtime.Restart(context.Background(), "missing"); !errors.Is(err, domainfault.ErrContainerNotFound) {
		t.Fatalf("expected ErrContainerNotFound, got %v", err)
	}
}
