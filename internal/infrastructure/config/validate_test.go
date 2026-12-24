package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadChaosConfig_RejectsUnusableValues(t *testing.T) {
	const valid = `experiments:
  - name: db-latency
    targetContainer: postgres
    enabled: true
    fault:
      type: network-latency
      delay: 300ms
    schedule:
      every: 30s
      jitter: 5s
`
	tests := []struct {
		name     string
		old, new string
		wantErr  string
	}{
		{"zero interval", "every: 30s", "every: 0s", "schedule.every"},
		{"negative interval", "every: 30s", "every: -30s", "schedule.every"},
		{"negative jitter", "jitter: 5s", "jitter: -5s", "schedule.jitter"},
		{"zero delay", "delay: 300ms", "delay: 0ms", "fault.delay"},
		{"negative delay", "delay: 300ms", "delay: -1s", "fault.delay"},
		{"misspelled field", "enabled: true", "enable: true", "enable"},
		{"empty file", valid, "", "at least one experiment"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "chaos.yaml")
			content := strings.Replace(valid, tt.old, tt.new, 1)
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("write file: %v", err)
			}

			_, err := LoadChaosConfig(path)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error mentioning %q, got %v", tt.wantErr, err)
			}
		})
	}
}
