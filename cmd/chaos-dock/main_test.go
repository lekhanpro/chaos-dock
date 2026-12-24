package main

import (
	"os"
	"path/filepath"
	"testing"

	configinfra "github.com/lekhanpro/chaos-dock/internal/infrastructure/config"
)

func TestSplitCSV(t *testing.T) {
	items := splitCSV("api, db ,,redis")
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	if items[0] != "api" || items[1] != "db" || items[2] != "redis" {
		t.Fatalf("unexpected CSV parse output: %#v", items)
	}
}

func TestWriteDefaultConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chaos.yaml")

	if err := writeDefaultConfig(path, false); err != nil {
		t.Fatalf("writeDefaultConfig returned error: %v", err)
	}

	if err := writeDefaultConfig(path, false); err == nil {
		t.Fatalf("expected error when writing existing config without force")
	}

	if err := writeDefaultConfig(path, true); err != nil {
		t.Fatalf("writeDefaultConfig(force) returned error: %v", err)
	}
}

func TestStarterConfigIsValidAndMatchesExample(t *testing.T) {
	const examplePath = "../../chaos.yaml.example"

	if _, err := configinfra.LoadChaosConfig(examplePath); err != nil {
		t.Fatalf("example config is invalid: %v", err)
	}
	example, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(example) != defaultChaosYAML {
		t.Fatal("chaos.yaml.example differs from the config written by -init-config")
	}
}

func TestRunOptions_OneCommandAtATime(t *testing.T) {
	for _, opts := range []runOptions{{}, {panic: true, targets: "api"}, {runOnce: true}} {
		if err := opts.validate(); err != nil {
			t.Errorf("%+v: unexpected error %v", opts, err)
		}
	}
	for _, opts := range []runOptions{{runOnce: true, panic: true}, {list: true, runScheduled: true}, {initConfig: true, validateConfig: true}} {
		if err := opts.validate(); err == nil {
			t.Errorf("%+v: expected an error", opts)
		}
	}
}
