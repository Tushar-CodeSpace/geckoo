package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAndEnvExpansion(t *testing.T) {
	t.Setenv("TEST_WEBHOOK_URL", "https://hooks.example.com/secret")
	t.Setenv("TEST_SNMP_COMM", "my-community")

	yamlContent := `
poll_interval_seconds: 15
storage:
  enabled: true
  path: "test.db"
  retention_days: 7
host:
  name: "edge-01"
  collect_cpu: true
  collect_memory: true
  collect_disk: true
targets:
  - name: "api-health"
    type: "http"
    http:
      url: "https://example.com/health"
      expected_status: 200
  - name: "core-switch"
    type: "snmp"
    snmp:
      host: "10.0.0.1"
      community: "${TEST_SNMP_COMM}"
alerts:
  webhooks:
    - name: "slack"
      type: "slack"
      url: "${TEST_WEBHOOK_URL}"
`
	cfgFile := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(cfgFile, []byte(yamlContent), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(cfgFile)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if cfg.PollIntervalSeconds != 15 {
		t.Fatalf("expected PollIntervalSeconds=15, got %d", cfg.PollIntervalSeconds)
	}
	if cfg.Targets[1].SNMP.Community != "my-community" {
		t.Fatalf("expected expanded SNMP community, got %q", cfg.Targets[1].SNMP.Community)
	}
	if cfg.Alerts.Webhooks[0].URL != "https://hooks.example.com/secret" {
		t.Fatalf("expected expanded webhook URL, got %q", cfg.Alerts.Webhooks[0].URL)
	}
}

func TestExampleConfigValidWithoutEnv(t *testing.T) {
	t.Setenv("SLACK_WEBHOOK_URL", "")
	t.Setenv("DISCORD_WEBHOOK_URL", "")
	t.Setenv("GENERIC_WEBHOOK_URL", "")
	t.Setenv("SNMP_COMMUNITY", "")

	cfg, err := Load(filepath.Join("..", "..", "config.example.yml"))
	if err != nil {
		t.Fatalf("expected config.example.yml to validate without webhook env vars: %v", err)
	}
	if len(cfg.Targets) == 0 {
		t.Fatalf("expected example targets in config.example.yml")
	}
}

func TestValidateRejectsInvalidTargets(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "duplicate target name",
			cfg: Config{
				Host: HostConfig{Name: "node1"},
				Targets: []TargetConfig{
					{Name: "node1", Type: TargetTCP, TCP: &TCPConfig{Host: "127.0.0.1", Port: 80}},
				},
			},
		},
		{
			name: "invalid tcp port",
			cfg: Config{
				Host: HostConfig{Name: "host"},
				Targets: []TargetConfig{
					{Name: "bad-tcp", Type: TargetTCP, TCP: &TCPConfig{Host: "127.0.0.1", Port: 70000}},
				},
			},
		},
		{
			name: "missing ssh auth",
			cfg: Config{
				Host: HostConfig{Name: "host"},
				Targets: []TargetConfig{
					{Name: "bad-ssh", Type: TargetSSH, SSH: &SSHConfig{Host: "10.0.0.5"}},
				},
			},
		},
		{
			name: "invalid http url",
			cfg: Config{
				Host: HostConfig{Name: "host"},
				Targets: []TargetConfig{
					{Name: "bad-http", Type: TargetHTTP, HTTP: &HTTPConfig{URL: "ftp://example.com"}},
				},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cfg.Validate(); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}

func TestPackagingConfigValid(t *testing.T) {
	cfg, err := Load(filepath.Join("..", "..", "packaging", "etc", "config.yml"))
	if err != nil {
		t.Fatalf("expected packaging/etc/config.yml to load cleanly: %v", err)
	}
	if len(cfg.Targets) != 0 {
		t.Fatalf("expected 0 active targets in packaging/etc/config.yml, got %d", len(cfg.Targets))
	}
}

func TestLoadTargetsEmptyArrayHintAndPasswordSSH(t *testing.T) {
	badYAML := `
host:
  enabled: true
targets: []
  - name: "node-2"
    type: "ssh"
    ssh:
      host: "192.168.5.246"
      user: "nido"
      password: "secret"
`
	badFile := filepath.Join(t.TempDir(), "bad.yml")
	if err := os.WriteFile(badFile, []byte(badYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(badFile); err == nil || !strings.Contains(err.Error(), `remove [] from "targets: []"`) {
		t.Fatalf("expected targets: [] hint in error, got %v", err)
	}

	goodYAML := strings.Replace(badYAML, "targets: []", "targets:", 1)
	goodFile := filepath.Join(t.TempDir(), "good.yml")
	if err := os.WriteFile(goodFile, []byte(goodYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(goodFile)
	if err != nil {
		t.Fatalf("expected password-based SSH config to load: %v", err)
	}
	if len(cfg.Targets) != 1 || cfg.Targets[0].SSH.Password != "secret" {
		t.Fatalf("unexpected parsed targets: %+v", cfg.Targets)
	}
}
