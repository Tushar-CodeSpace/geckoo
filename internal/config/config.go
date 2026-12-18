package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// TargetType identifies the agentless monitoring protocol for a target.
type TargetType string

const (
	TargetSSH  TargetType = "ssh"
	TargetHTTP TargetType = "http"
	TargetTCP  TargetType = "tcp"
	TargetICMP TargetType = "icmp"
	TargetSNMP TargetType = "snmp"
)

// Config is the root configuration structure for geckoo.
type Config struct {
	PollIntervalSeconds int            `yaml:"poll_interval_seconds"`
	MaxConcurrency      int            `yaml:"max_concurrency"`
	Storage             StorageConfig  `yaml:"storage"`
	Host                HostConfig     `yaml:"host"`
	Targets             []TargetConfig `yaml:"targets"`
	Alerts              AlertsConfig   `yaml:"alerts"`
}

// StorageConfig configures local SQLite metric and event persistence.
type StorageConfig struct {
	Enabled       *bool  `yaml:"enabled"`
	Path          string `yaml:"path"`
	RetentionDays int    `yaml:"retention_days"`
}

// IsEnabled returns whether SQLite storage is enabled (default true).
func (s StorageConfig) IsEnabled() bool {
	if s.Enabled == nil {
		return true
	}
	return *s.Enabled
}

// HostConfig defines monitoring settings for this local machine.
type HostConfig struct {
	Enabled       *bool           `yaml:"enabled"`
	Name          string          `yaml:"name"`
	CollectCPU    bool            `yaml:"collect_cpu"`
	CollectMemory bool            `yaml:"collect_memory"`
	CollectDisk   bool            `yaml:"collect_disk"`
	DiskMount     string          `yaml:"disk_mount"`
	Thresholds    ThresholdConfig `yaml:"thresholds"`
}

// IsEnabled returns whether local host monitoring is enabled (default true).
func (h HostConfig) IsEnabled() bool {
	if h.Enabled == nil {
		return true
	}
	return *h.Enabled
}

// TargetConfig defines a single agentless remote monitoring target.
type TargetConfig struct {
	Name           string            `yaml:"name"`
	Type           TargetType        `yaml:"type"`
	Enabled        *bool             `yaml:"enabled"`
	TimeoutSeconds int               `yaml:"timeout_seconds"`
	Tags           map[string]string `yaml:"tags"`
	SSH            *SSHConfig        `yaml:"ssh"`
	HTTP           *HTTPConfig       `yaml:"http"`
	TCP            *TCPConfig        `yaml:"tcp"`
	ICMP           *ICMPConfig       `yaml:"icmp"`
	SNMP           *SNMPConfig       `yaml:"snmp"`
	Thresholds     ThresholdConfig   `yaml:"thresholds"`
}

// IsEnabled returns whether this target is enabled (default true).
func (t TargetConfig) IsEnabled() bool {
	if t.Enabled == nil {
		return true
	}
	return *t.Enabled
}

// SSHConfig configures agentless Linux/Unix monitoring over SSH.
type SSHConfig struct {
	Host                  string `yaml:"host"`
	Port                  int    `yaml:"port"`
	User                  string `yaml:"user"`
	KeyPath               string `yaml:"key_path"`
	Passphrase            string `yaml:"passphrase"`
	Password              string `yaml:"password"`
	KnownHostsPath        string `yaml:"known_hosts_path"`
	InsecureIgnoreHostKey bool   `yaml:"insecure_ignore_host_key"`
	DiskMount             string `yaml:"disk_mount"`
	CollectCPU            *bool  `yaml:"collect_cpu"`
	CollectMemory         *bool  `yaml:"collect_memory"`
	CollectDisk           *bool  `yaml:"collect_disk"`
}

// ShouldCollectCPU returns true if CPU load should be collected via SSH.
func (s SSHConfig) ShouldCollectCPU() bool {
	return s.CollectCPU == nil || *s.CollectCPU
}

// ShouldCollectMemory returns true if memory usage should be collected via SSH.
func (s SSHConfig) ShouldCollectMemory() bool {
	return s.CollectMemory == nil || *s.CollectMemory
}

// ShouldCollectDisk returns true if disk usage should be collected via SSH.
func (s SSHConfig) ShouldCollectDisk() bool {
	return s.CollectDisk == nil || *s.CollectDisk
}

// HTTPConfig configures HTTP/HTTPS endpoint and TLS certificate checks.
type HTTPConfig struct {
	URL                string            `yaml:"url"`
	Method             string            `yaml:"method"`
	ExpectedStatus     int               `yaml:"expected_status"`
	ExpectedStatuses   []int             `yaml:"expected_statuses"`
	Headers            map[string]string `yaml:"headers"`
	BodyContains       string            `yaml:"body_contains"`
	InsecureSkipVerify bool              `yaml:"insecure_skip_verify"`
	CheckTLS           *bool             `yaml:"check_tls"`
}

// ShouldCheckTLS returns true if TLS certificate inspection should run (default true for https).
func (h HTTPConfig) ShouldCheckTLS() bool {
	if h.CheckTLS != nil {
		return *h.CheckTLS
	}
	return strings.HasPrefix(strings.ToLower(h.URL), "https://")
}

// TCPConfig configures raw TCP port reachability checks.
type TCPConfig struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

// ICMPConfig configures ICMP echo / ping availability checks.
type ICMPConfig struct {
	Host  string `yaml:"host"`
	Count int    `yaml:"count"`
}

// SNMPConfig configures agentless SNMPv1/v2c/v3 polling.
type SNMPConfig struct {
	Host      string          `yaml:"host"`
	Port      int             `yaml:"port"`
	Version   string          `yaml:"version"`
	Community string          `yaml:"community"`
	V3        *SNMPV3Config   `yaml:"v3"`
	OIDs      []SNMPOIDConfig `yaml:"oids"`
}

// SNMPV3Config configures USM credentials for SNMPv3.
type SNMPV3Config struct {
	Username      string `yaml:"username"`
	SecurityLevel string `yaml:"security_level"` // noAuthNoPriv, authNoPriv, authPriv
	AuthProtocol  string `yaml:"auth_protocol"`  // MD5, SHA, SHA256
	AuthPassword  string `yaml:"auth_password"`
	PrivProtocol  string `yaml:"priv_protocol"` // DES, AES
	PrivPassword  string `yaml:"priv_password"`
}

// SNMPOIDConfig maps an arbitrary OID to a friendly metric name.
type SNMPOIDConfig struct {
	Name string `yaml:"name"`
	OID  string `yaml:"oid"`
}

// ThresholdConfig defines optional warning/critical thresholds per host or target.
type ThresholdConfig struct {
	CPULoadWarn       float64 `yaml:"cpu_load_warn"`
	CPULoadCrit       float64 `yaml:"cpu_load_crit"`
	MemPctWarn        float64 `yaml:"mem_pct_warn"`
	MemPctCrit        float64 `yaml:"mem_pct_crit"`
	DiskPctWarn       float64 `yaml:"disk_pct_warn"`
	DiskPctCrit       float64 `yaml:"disk_pct_crit"`
	LatencyMsWarn     float64 `yaml:"latency_ms_warn"`
	LatencyMsCrit     float64 `yaml:"latency_ms_crit"`
	TLSExpiryWarnDays int     `yaml:"tls_expiry_warn_days"`
	TLSExpiryCritDays int     `yaml:"tls_expiry_crit_days"`
}

// AlertsConfig configures alerting behavior and notification destinations.
type AlertsConfig struct {
	CooldownSeconds  int             `yaml:"cooldown_seconds"`
	NotifyOnRecovery *bool           `yaml:"notify_on_recovery"`
	Webhooks         []WebhookConfig `yaml:"webhooks"`
}

// ShouldNotifyOnRecovery returns true if recovery alerts should be sent (default true).
func (a AlertsConfig) ShouldNotifyOnRecovery() bool {
	return a.NotifyOnRecovery == nil || *a.NotifyOnRecovery
}

// WebhookConfig configures a webhook, Slack, or Discord alert destination.
type WebhookConfig struct {
	Name        string            `yaml:"name"`
	Type        string            `yaml:"type"` // generic, slack, discord
	URL         string            `yaml:"url"`
	Headers     map[string]string `yaml:"headers"`
	MinSeverity string            `yaml:"min_severity"` // warning, critical
}

// DefaultConfig returns a zero-config local monitoring configuration when no config file is supplied.
func DefaultConfig() Config {
	disabled := false
	cfg := Config{
		Storage: StorageConfig{
			Enabled: &disabled,
		},
		Host: HostConfig{
			CollectCPU:    true,
			CollectMemory: true,
			CollectDisk:   true,
			DiskMount:     "/",
			Thresholds: ThresholdConfig{
				CPULoadWarn: 4.0,
				CPULoadCrit: 8.0,
				MemPctWarn:  85.0,
				MemPctCrit:  95.0,
				DiskPctWarn: 85.0,
				DiskPctCrit: 95.0,
			},
		},
	}
	applyDefaults(&cfg)
	return cfg
}

// Load reads, expands environment variables, parses, defaults, and validates YAML config.
func Load(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config file: %w", err)
	}

	expanded := expandEnvKeepUnknown(string(raw))

	var cfg Config
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		if hasInlineEmptyTargets(expanded) {
			return Config{}, fmt.Errorf("parse yaml: %w (hint: remove [] from \"targets: []\" when adding targets below it)", err)
		}
		return Config{}, fmt.Errorf("parse yaml: %w", err)
	}

	applyDefaults(&cfg)
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func hasInlineEmptyTargets(raw string) bool {
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "targets: []" || strings.HasPrefix(trimmed, "targets: [] ") || strings.HasPrefix(trimmed, "targets: []#") {
			return true
		}
	}
	return false
}

// expandEnvKeepUnknown replaces ${VAR} if VAR is set in the environment, leaving unset placeholders intact or empty safely.
func expandEnvKeepUnknown(s string) string {
	return os.Expand(s, func(key string) string {
		if val, ok := os.LookupEnv(key); ok {
			return val
		}
		return ""
	})
}

func expandHome(p string) string {
	if p == "" || !strings.HasPrefix(p, "~/") {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, p[2:])
	}
	return p
}

// applyDefaults ensures missing values have safe fallbacks.
func applyDefaults(cfg *Config) {
	if cfg.PollIntervalSeconds <= 0 {
		cfg.PollIntervalSeconds = 10
	}
	if cfg.MaxConcurrency <= 0 {
		cfg.MaxConcurrency = 16
	}
	if cfg.Storage.Path == "" {
		cfg.Storage.Path = "geckoo.db"
	}
	if cfg.Storage.RetentionDays <= 0 {
		cfg.Storage.RetentionDays = 30
	}

	if cfg.Host.Name == "" {
		if hostname, err := os.Hostname(); err == nil {
			cfg.Host.Name = hostname
		} else {
			cfg.Host.Name = "local-host"
		}
	}
	if cfg.Host.DiskMount == "" {
		cfg.Host.DiskMount = "/"
	}

	if cfg.Alerts.CooldownSeconds <= 0 {
		cfg.Alerts.CooldownSeconds = 300
	}
	for i := range cfg.Alerts.Webhooks {
		if cfg.Alerts.Webhooks[i].Type == "" {
			cfg.Alerts.Webhooks[i].Type = "generic"
		}
		if cfg.Alerts.Webhooks[i].MinSeverity == "" {
			cfg.Alerts.Webhooks[i].MinSeverity = "warning"
		}
	}

	for i := range cfg.Targets {
		t := &cfg.Targets[i]
		if t.TimeoutSeconds <= 0 {
			t.TimeoutSeconds = 5
		}
		if t.Thresholds.TLSExpiryWarnDays <= 0 {
			t.Thresholds.TLSExpiryWarnDays = 14
		}
		if t.Thresholds.TLSExpiryCritDays <= 0 {
			t.Thresholds.TLSExpiryCritDays = 3
		}
		switch t.Type {
		case TargetSSH:
			if t.SSH != nil {
				if t.SSH.Port <= 0 {
					t.SSH.Port = 22
				}
				if t.SSH.User == "" {
					t.SSH.User = "root"
				}
				if t.SSH.DiskMount == "" {
					t.SSH.DiskMount = "/"
				}
				t.SSH.KeyPath = expandHome(t.SSH.KeyPath)
				t.SSH.KnownHostsPath = expandHome(t.SSH.KnownHostsPath)
			}
		case TargetHTTP:
			if t.HTTP != nil {
				if t.HTTP.Method == "" {
					t.HTTP.Method = "GET"
				}
				if t.HTTP.ExpectedStatus == 0 && len(t.HTTP.ExpectedStatuses) == 0 {
					t.HTTP.ExpectedStatus = 200
				}
			}
		case TargetICMP:
			if t.ICMP != nil && t.ICMP.Count <= 0 {
				t.ICMP.Count = 3
			}
		case TargetSNMP:
			if t.SNMP != nil {
				if t.SNMP.Port <= 0 {
					t.SNMP.Port = 161
				}
				if t.SNMP.Version == "" {
					t.SNMP.Version = "2c"
				}
				if t.SNMP.Community == "" && t.SNMP.Version != "3" {
					t.SNMP.Community = "public"
				}
			}
		}
	}
}

// Validate checks configuration correctness and reports actionable errors.
func (c Config) Validate() error {
	seen := make(map[string]struct{})
	if c.Host.IsEnabled() {
		seen[c.Host.Name] = struct{}{}
	}

	for i, t := range c.Targets {
		if strings.TrimSpace(t.Name) == "" {
			return fmt.Errorf("targets[%d]: name is required", i)
		}
		if _, dup := seen[t.Name]; dup {
			return fmt.Errorf("targets[%d]: duplicate target name %q", i, t.Name)
		}
		seen[t.Name] = struct{}{}

		if !t.IsEnabled() {
			continue
		}

		switch t.Type {
		case TargetSSH:
			if t.SSH == nil || strings.TrimSpace(t.SSH.Host) == "" {
				return fmt.Errorf("target %q: ssh.host is required", t.Name)
			}
			if t.SSH.KeyPath == "" && t.SSH.Password == "" {
				return fmt.Errorf("target %q: either ssh.key_path or ssh.password is required", t.Name)
			}
		case TargetHTTP:
			if t.HTTP == nil || strings.TrimSpace(t.HTTP.URL) == "" {
				return fmt.Errorf("target %q: http.url is required", t.Name)
			}
			u, err := url.Parse(t.HTTP.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("target %q: invalid http.url %q", t.Name, t.HTTP.URL)
			}
		case TargetTCP:
			if t.TCP == nil || strings.TrimSpace(t.TCP.Host) == "" {
				return fmt.Errorf("target %q: tcp.host is required", t.Name)
			}
			if t.TCP.Port < 1 || t.TCP.Port > 65535 {
				return fmt.Errorf("target %q: tcp.port must be between 1 and 65535", t.Name)
			}
		case TargetICMP:
			if t.ICMP == nil || strings.TrimSpace(t.ICMP.Host) == "" {
				return fmt.Errorf("target %q: icmp.host is required", t.Name)
			}
		case TargetSNMP:
			if t.SNMP == nil || strings.TrimSpace(t.SNMP.Host) == "" {
				return fmt.Errorf("target %q: snmp.host is required", t.Name)
			}
			switch t.SNMP.Version {
			case "1", "2c", "3":
			default:
				return fmt.Errorf("target %q: unsupported snmp.version %q (use 1, 2c, or 3)", t.Name, t.SNMP.Version)
			}
			if t.SNMP.Version == "3" && (t.SNMP.V3 == nil || strings.TrimSpace(t.SNMP.V3.Username) == "") {
				return fmt.Errorf("target %q: snmp.v3.username is required for SNMPv3", t.Name)
			}
		default:
			return fmt.Errorf("target %q: unknown type %q", t.Name, t.Type)
		}
	}

	for i, w := range c.Alerts.Webhooks {
		if strings.TrimSpace(w.URL) == "" {
			return fmt.Errorf("alerts.webhooks[%d]: url is required", i)
		}
		switch strings.ToLower(w.Type) {
		case "generic", "slack", "discord":
		default:
			return fmt.Errorf("alerts.webhooks[%d]: unknown type %q", i, w.Type)
		}
	}

	return nil
}
