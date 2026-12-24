# Chaos-Dock

Chaos-Dock is a local chaos engineering toolkit for Docker workloads. It is designed as a production-style Go project with clean architecture, explicit safety controls, and reproducible experiment definitions.

Primary goals:

- Validate resilience behavior before deployment.
- Make fault injection explicit, observable, and reversible.
- Keep implementation idiomatic for infrastructure engineering (Go, Docker SDK, Linux namespaces, `tc`).

## Why This Project

Most local testing focuses on happy-path behavior. Chaos-Dock targets the opposite: dependency failure, latency spikes, and process termination.

Instead of modifying application code, Chaos-Dock injects failures at the container and OS namespace level:

- Network faults: `tc netem` inside the target container network namespace.
- Process faults: Unix signals via Docker API (`SIGTERM`, `SIGKILL`, etc.).
- Recovery: panic-button rollback that removes qdisc state and restarts impacted containers, including from a separate terminal or a later run.

## Current Features

- Zero-friction config bootstrap (`-init-config`) and config validation (`-validate-config`).
- Container discovery from Docker daemon (`-list` mode).
- Latency injector (`network-latency`) using `nsenter` + `tc qdisc netem`.
- Kill injector (`kill`) with signal validation.
- `chaos.yaml` experiment definitions.
- One-shot execution (`-run-once`).
- Continuous schedule execution with jitter (`-run-scheduled`).
- Panic rollback (`-panic`) with an on-disk target registry.
- Bubble Tea start screen that lists the available commands.
- Cross-platform helper scripts (`scripts/run-local.ps1`, `scripts/run-local.sh`).
- GitHub Actions CI (`golangci-lint`, `govulncheck`, `go test`) and a GitHub Pages website.

## Repository Layout

```text
chaos-dock/
|-- cmd/
|   `-- chaos-dock/                  # CLI entrypoint
|-- internal/
|   |-- domain/
|   |   |-- config/                  # experiment model
|   |   `-- fault/                   # domain fault contracts + errors
|   |-- application/
|   |   |-- engine/                  # runner + scheduler
|   |   |-- safety/                  # panic button + target registry
|   |   `-- ui/                      # Bubble Tea model
|   `-- infrastructure/
|       |-- config/                  # YAML loader + validation
|       |-- docker/                  # Docker runtime adapter
|       `-- fault/                   # network + kill injectors
|-- pkg/
|   `-- chaosdock/                   # public version package
|-- docs/                            # GitHub Pages website
`-- .github/workflows/               # CI + Pages workflows
```

## Architecture

### Domain Layer

- `internal/domain/fault`: fault interfaces and typed domain errors.
- `internal/domain/config`: experiment schema.

No Docker or CLI dependencies exist here.

### Application Layer

- `engine.Runner`: executes experiment intent (`network-latency`, `kill`).
- `engine.RunScheduled`: recurring execution with schedule + jitter.
- `safety.PanicButton`: rollback and restart orchestration.
- `safety.TargetRegistry`: records impacted containers on disk so any later run can roll them back.

This layer coordinates use-cases and policy.

### Infrastructure Layer

- Docker runtime adapter (`ContainerPID`, `ListRunningContainers`, `Kill`, `Restart`).
- YAML config loader + validation.
- Linux latency injector (namespace entry + `tc` execution).
- Kill injector (signal normalization and delivery via Docker API).

This layer talks to the outside world.

## How It Works (OS-Level)

For network latency injection:

1. Inspect container through Docker SDK and read `State.Pid`.
2. Enter namespace with:
   - `nsenter --target <PID> --net -- tc ...`
3. Apply qdisc:
   - `tc qdisc replace dev eth0 root netem delay 500000us`
4. Revert:
   - `tc qdisc del dev eth0 root`

For process kill faults:

1. Resolve target container ID/name.
2. Validate requested signal (`SIGTERM`, `SIGKILL`, etc.).
3. Call Docker API `ContainerKill`.

For panic recovery:

1. Resolve explicit or tracked target set.
2. Best-effort revert network qdisc per target.
3. Restart containers per target.
4. Untrack every container that was rolled back. Containers that failed stay tracked, so `-panic` can be repeated.

## Limits of Latency Injection

- Only the network namespace is entered. `tc` runs from the host, so target images do not need `iproute2` and distroless or scratch images work. If the host has no `tc`, the run fails with `ErrIPRoute2Missing`.
- The Docker Engine must run on the same Linux machine as Chaos-Dock, because its container PIDs are used locally. Do not use latency experiments with a remote `DOCKER_HOST` or with Docker Desktop, where the PIDs belong to another machine.
- The delay applies to outgoing traffic on the container's `eth0`.
- Containers on the host network are refused (`ErrHostNetwork`), because the delay would slow down the whole machine.
- A delay stays active after Chaos-Dock exits, until `-panic` or a container restart removes it.

## Configuration (`chaos.yaml`)

Example:

```yaml
experiments:
  - name: db-latency
    targetContainer: postgres
    enabled: true
    fault:
      type: network-latency
      delay: 500ms
    schedule:
      every: 60s
      jitter: 5s

  - name: kill-db
    targetContainer: postgres
    enabled: true
    fault:
      type: kill
      signal: SIGTERM
    schedule:
      every: 120s
```

Supported fields:

- `experiments[].name`: required
- `experiments[].targetContainer`: required
- `experiments[].enabled`: `true` to run the experiment, defaults to `false`
- `experiments[].fault.type`: `network-latency` or `kill`
- `experiments[].fault.delay`: required duration for `network-latency`, at least `1us`
- `experiments[].fault.signal`: optional for `kill`, defaults to `SIGKILL` (also `SIGTERM`, `SIGINT`, `SIGQUIT`, `SIGHUP`, `SIGUSR1`, `SIGUSR2`)
- `experiments[].schedule.every`: required duration greater than zero
- `experiments[].schedule.jitter`: optional duration, a random extra wait of up to this long

Unknown fields are rejected, so a misspelled key is an error rather than a silently ignored setting.

## CLI Usage

On Linux, latency experiments and `-panic` need root. `-panic` removes any delay before it restarts a container, even if the only fault was `kill`. Build the binary first and run it with `sudo`:

```bash
go build -o bin/chaos-dock ./cmd/chaos-dock
sudo ./bin/chaos-dock -run-once -config chaos.yaml
sudo ./bin/chaos-dock -panic
```

The other commands only need access to the Docker daemon. Use one command flag at a time.

### Initialize Starter Config

```bash
go run ./cmd/chaos-dock -init-config -config chaos.yaml
```

Use `-force` to overwrite an existing file.

### Validate Config

```bash
go run ./cmd/chaos-dock -validate-config -config chaos.yaml
```

### Start Screen

```bash
go run ./cmd/chaos-dock
```

### List Running Containers

```bash
go run ./cmd/chaos-dock -list
```

### Run Enabled Experiments Once

```bash
go run ./cmd/chaos-dock -run-once -config chaos.yaml
```

### Run Scheduled Experiments Continuously

```bash
go run ./cmd/chaos-dock -run-scheduled -config chaos.yaml
```

### Panic Rollback

```bash
go run ./cmd/chaos-dock -panic -targets "postgres,api"
```

If `-targets` is omitted, every tracked container is rolled back. `-run-once` and `-run-scheduled` record the containers they touch in the user cache directory (`~/.cache/chaos-dock/targets` on Linux), so `-panic` works after they exit or from another terminal. Run both as the same user: with `sudo`, both should use `sudo`. If nothing is tracked, `-panic` exits with an error.

### Helper Scripts (Recommended for quick local usage)

PowerShell:

```powershell
./scripts/run-local.ps1 -Action init -Config chaos.yaml
./scripts/run-local.ps1 -Action validate -Config chaos.yaml
./scripts/run-local.ps1 -Action list
./scripts/run-local.ps1 -Action run-once -Config chaos.yaml
```

Bash:

```bash
./scripts/run-local.sh init chaos.yaml
./scripts/run-local.sh validate chaos.yaml
./scripts/run-local.sh list
./scripts/run-local.sh run-once chaos.yaml
```

## Safety Model

- Explicit timeout controls for host command execution (`exec.CommandContext`).
- Typed error mapping for:
  - missing namespace tooling,
  - missing `tc` / `iproute2`,
  - permission errors,
  - command timeout,
  - generic command failure.
- Best-effort rollback keeps moving even when one target fails, and failed targets stay tracked.
- `-run-once` exits with status 1 if any experiment fails.
- Signal validation prevents arbitrary or malformed kill requests.

## Development

Prerequisites:

- Go 1.26+
- Docker Engine running locally
- For latency experiments: a Linux host with `nsenter` (util-linux) and `tc` (iproute2), and root

Install Go (Windows):

1. Download the latest Windows AMD64 archive from `https://go.dev/dl/`.
2. Extract to a stable path (example: `C:\Users\<you>\tools\go`).
3. Add `...\go\bin` to user `PATH`.

Clone and run:

```bash
git clone https://github.com/lekhanpro/chaos-dock.git
cd chaos-dock
go run ./cmd/chaos-dock -list
```

Test:

```bash
go test ./...
```

The tests need neither Docker nor root. One test runs the real `nsenter` and `tc` inside an unprivileged user namespace; it is skipped where such namespaces are unavailable.

## CI and Quality Gates

GitHub Actions:

- `.github/workflows/ci.yml`
  - `go mod tidy -diff`
  - `golangci-lint`
  - `govulncheck`
  - `go build ./...`, `go test -race ./...`
  - `go vet` for Windows and macOS
- `.github/workflows/pages.yml`
  - deploy static site from `docs/`

## GitHub Pages

Project website:

- https://lekhanpro.github.io/chaos-dock/

Source:

- `docs/index.html`
- `docs/assets/styles.css`
- `docs/assets/app.js`

## Roadmap

Near-term:

- Fault chaining and experiment phases (warmup, blast, cooldown).
- Metrics sink integration (Prometheus/OpenTelemetry).
- TUI container graph and live event stream.
- Sidecar-assisted latency mode for Docker Desktop and remote engines.
- Multi-fault campaign runner with report export.

## Contributing

1. Fork the repository.
2. Create a feature branch.
3. Keep architecture boundaries intact (`domain` -> `application` -> `infrastructure`).
4. Add or update tests where behavior changes.
5. Open a pull request with rationale and risk notes.

## Version

Current project version: `0.3.0` (`pkg/chaosdock/version.go`)
