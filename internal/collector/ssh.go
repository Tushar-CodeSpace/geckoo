package collector

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/config"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// SSHMetrics holds parsed metrics from an agentless SSH probe.
type SSHMetrics struct {
	Load1m      float64
	MemUsedPct  float64
	DiskUsedPct float64
	UptimeSec   float64
	TempC       float64
	TempSensor  string
	HasTemp     bool
	OSInfo      string
}

// SSHPool maintains one persistent authenticated SSH client per target across
// poll cycles and reconnects automatically if the underlying connection drops.
type SSHPool struct {
	mu      sync.Mutex
	entries map[string]*sshPoolEntry
}

type sshPoolEntry struct {
	mu          sync.Mutex
	fingerprint string
	client      *ssh.Client
}

// NewSSHPool creates an empty persistent SSH connection pool.
func NewSSHPool() *SSHPool {
	return &SSHPool{entries: make(map[string]*sshPoolEntry)}
}

// Close terminates all cached SSH connections held by the pool.
func (p *SSHPool) Close() error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	entries := make([]*sshPoolEntry, 0, len(p.entries))
	for _, e := range p.entries {
		entries = append(entries, e)
	}
	p.entries = make(map[string]*sshPoolEntry)
	p.mu.Unlock()

	var firstErr error
	for _, e := range entries {
		e.mu.Lock()
		if e.client != nil {
			if err := e.client.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
			e.client = nil
		}
		e.mu.Unlock()
	}
	return firstErr
}

func (p *SSHPool) entryFor(name string) *sshPoolEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.entries[name]
	if !ok {
		e = &sshPoolEntry{}
		p.entries[name] = e
	}
	return e
}

// Check runs the SSH probe for target using a pooled persistent SSH connection,
// dialing once and reconnecting only if the cached connection fails.
func (p *SSHPool) Check(ctx context.Context, target config.TargetConfig) CheckResult {
	if p == nil {
		return CheckSSH(ctx, target)
	}

	cfg := target.SSH
	endpoint := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	res := newResult(target.Name, string(config.TargetSSH), endpoint, target.Tags)
	start := time.Now()
	timeout := sshTimeout(target)
	fp := sshConfigFingerprint(target)

	entry := p.entryFor(target.Name)
	entry.mu.Lock()
	defer entry.mu.Unlock()

	if entry.client != nil && entry.fingerprint != fp {
		_ = entry.client.Close()
		entry.client = nil
	}

	var raw string
	var reconnectable bool
	var err error

	if entry.client != nil {
		raw, reconnectable, err = runSSHProbe(ctx, entry.client, cfg.DiskMount, timeout)
		if err != nil && reconnectable {
			_ = entry.client.Close()
			entry.client = nil
		}
	}

	if entry.client == nil && (err == nil || (reconnectable && ctx.Err() == nil)) {
		var client *ssh.Client
		client, err = dialSSHClient(ctx, target, timeout)
		if err == nil {
			entry.client = client
			entry.fingerprint = fp
			raw, reconnectable, err = runSSHProbe(ctx, client, cfg.DiskMount, timeout)
			if err != nil && reconnectable {
				_ = entry.client.Close()
				entry.client = nil
			}
		}
	}

	res.LatencyMs = elapsedMs(start)
	if err != nil {
		return markSSHDown(res, err)
	}
	return applySSHMetrics(res, raw, cfg)
}

// CheckSSH connects to a remote Linux/Unix host via SSH and collects host metrics without an agent.
func CheckSSH(ctx context.Context, target config.TargetConfig) CheckResult {
	cfg := target.SSH
	endpoint := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	res := newResult(target.Name, string(config.TargetSSH), endpoint, target.Tags)
	start := time.Now()
	timeout := sshTimeout(target)

	client, err := dialSSHClient(ctx, target, timeout)
	if err != nil {
		res.LatencyMs = elapsedMs(start)
		return markSSHDown(res, err)
	}
	defer client.Close()

	raw, _, err := runSSHProbe(ctx, client, cfg.DiskMount, timeout)
	res.LatencyMs = elapsedMs(start)
	if err != nil {
		return markSSHDown(res, err)
	}
	return applySSHMetrics(res, raw, cfg)
}

func sshTimeout(target config.TargetConfig) time.Duration {
	if target.TimeoutSeconds <= 0 {
		return 5 * time.Second
	}
	return time.Duration(target.TimeoutSeconds) * time.Second
}

func sshConfigFingerprint(target config.TargetConfig) string {
	cfg := target.SSH
	return fmt.Sprintf("%s:%d|%s|%s|%s|%s|%s|%t",
		cfg.Host, cfg.Port, cfg.User, cfg.KeyPath, cfg.Passphrase, cfg.KnownHostsPath, cfg.Password, cfg.InsecureIgnoreHostKey)
}

func dialSSHClient(ctx context.Context, target config.TargetConfig, timeout time.Duration) (*ssh.Client, error) {
	cfg := target.SSH
	endpoint := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)

	authMethods, err := buildSSHAuth(cfg)
	if err != nil {
		return nil, err
	}

	hostKeyCB, err := buildHostKeyCallback(cfg)
	if err != nil {
		return nil, err
	}

	clientCfg := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCB,
		Timeout:         timeout,
	}

	dialer := net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", endpoint)
	if err != nil {
		return nil, fmt.Errorf("ssh dial: %w", err)
	}

	if !cfg.InsecureIgnoreHostKey {
		// Align HostKeyAlgorithms with keys recorded in known_hosts so Go's SSH client
		// doesn't negotiate an unrecorded algorithm (e.g. ECDSA when only ed25519 is stored).
		if algos := preferredHostKeyAlgorithms(hostKeyCB, endpoint, conn.RemoteAddr()); len(algos) > 0 {
			clientCfg.HostKeyAlgorithms = algos
		}
	}

	sshConn, chans, reqs, err := ssh.NewClientConn(conn, endpoint, clientCfg)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ssh handshake: %w", err)
	}
	return ssh.NewClient(sshConn, chans, reqs), nil
}

func runSSHProbe(ctx context.Context, client *ssh.Client, diskMount string, timeout time.Duration) (string, bool, error) {
	probeCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		probeCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	session, err := client.NewSession()
	if err != nil {
		return "", true, fmt.Errorf("ssh session: %w", err)
	}
	defer session.Close()

	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr

	cmd := buildSSHProbeCommand(diskMount)
	done := make(chan error, 1)
	go func() {
		done <- session.Run(cmd)
	}()

	select {
	case <-probeCtx.Done():
		_ = session.Signal(ssh.SIGKILL)
		_ = session.Close()
		return "", true, fmt.Errorf("ssh probe canceled: %w", probeCtx.Err())
	case err = <-done:
	}

	if err != nil && stdout.Len() == 0 {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		var exitErr *ssh.ExitError
		reconnectable := !errors.As(err, &exitErr)
		return "", reconnectable, fmt.Errorf("ssh exec: %s", errMsg)
	}

	return stdout.String(), false, nil
}

func markSSHDown(res CheckResult, err error) CheckResult {
	res.Status = StatusDown
	res.Error = err.Error()
	res.Summary = res.Error
	return res
}

func applySSHMetrics(res CheckResult, raw string, cfg *config.SSHConfig) CheckResult {
	metrics, parseErr := parseSSHProbeOutput(raw, cfg)
	if parseErr != nil {
		return markSSHDown(res, parseErr)
	}

	var parts []string
	if cfg.ShouldCollectCPU() {
		res.Metrics["load_1m"] = metrics.Load1m
		parts = append(parts, fmt.Sprintf("Load %.2f", metrics.Load1m))
	}
	if cfg.ShouldCollectMemory() {
		res.Metrics["mem_used_pct"] = metrics.MemUsedPct
		parts = append(parts, fmt.Sprintf("RAM %.1f%%", metrics.MemUsedPct))
	}
	if cfg.ShouldCollectDisk() {
		res.Metrics["disk_used_pct"] = metrics.DiskUsedPct
		parts = append(parts, fmt.Sprintf("Disk(%s) %.1f%%", cfg.DiskMount, metrics.DiskUsedPct))
	}
	if metrics.HasTemp {
		res.Metrics["temp_c"] = metrics.TempC
		if metrics.TempSensor != "" {
			res.Details["thermal_sensor"] = metrics.TempSensor
		}
		parts = append(parts, fmt.Sprintf("Temp %.1f°C", metrics.TempC))
	}
	if metrics.UptimeSec > 0 {
		res.Metrics["uptime_sec"] = metrics.UptimeSec
		res.Details["uptime"] = formatDurationSec(metrics.UptimeSec)
	}
	if metrics.OSInfo != "" {
		res.Details["os"] = metrics.OSInfo
	}
	res.Summary = strings.Join(parts, " | ")
	return res
}

func buildSSHAuth(cfg *config.SSHConfig) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod

	if cfg.KeyPath != "" {
		keyBytes, err := os.ReadFile(cfg.KeyPath)
		if err != nil {
			return nil, fmt.Errorf("read ssh key %q: %w", cfg.KeyPath, err)
		}
		var signer ssh.Signer
		if cfg.Passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(keyBytes, []byte(cfg.Passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey(keyBytes)
		}
		if err != nil {
			return nil, fmt.Errorf("parse ssh key %q: %w", cfg.KeyPath, err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}

	if cfg.Password != "" {
		password := cfg.Password
		methods = append(methods,
			ssh.Password(password),
			ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = password
				}
				return answers, nil
			}),
		)
	}

	if len(methods) == 0 {
		return nil, fmt.Errorf("no ssh authentication method configured")
	}
	return methods, nil
}

func buildHostKeyCallback(cfg *config.SSHConfig) (ssh.HostKeyCallback, error) {
	if cfg.InsecureIgnoreHostKey {
		return ssh.InsecureIgnoreHostKey(), nil
	}

	khPath := cfg.KnownHostsPath
	if khPath == "" {
		if home, err := os.UserHomeDir(); err == nil {
			candidate := filepath.Join(home, ".ssh", "known_hosts")
			if _, statErr := os.Stat(candidate); statErr == nil {
				khPath = candidate
			}
		}
	}

	if khPath == "" {
		return nil, fmt.Errorf("ssh known_hosts_path not set and ~/.ssh/known_hosts not found (set insecure_ignore_host_key: true to skip verification)")
	}

	cb, err := knownhosts.New(khPath)
	if err != nil {
		return nil, fmt.Errorf("load known_hosts %q: %w", khPath, err)
	}
	return cb, nil
}

// preferredHostKeyAlgorithms queries a known_hosts callback for key types already
// trusted for endpoint so the SSH handshake negotiates a matching algorithm.
func preferredHostKeyAlgorithms(cb ssh.HostKeyCallback, endpoint string, remote net.Addr) []string {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil
	}
	probeKey, err := ssh.NewPublicKey(pub)
	if err != nil {
		return nil
	}

	var keyErr *knownhosts.KeyError
	if !errors.As(cb(endpoint, remote, probeKey), &keyErr) || len(keyErr.Want) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(keyErr.Want))
	var algos []string
	addAlgo := func(a string) {
		if _, ok := seen[a]; ok {
			return
		}
		seen[a] = struct{}{}
		algos = append(algos, a)
	}

	for _, want := range keyErr.Want {
		keyType := want.Key.Type()
		if keyType == ssh.KeyAlgoRSA {
			addAlgo(ssh.KeyAlgoRSASHA512)
			addAlgo(ssh.KeyAlgoRSASHA256)
			addAlgo(ssh.KeyAlgoRSA)
		} else {
			addAlgo(keyType)
		}
	}
	return algos
}

func buildSSHProbeCommand(diskMount string) string {
	quotedMount := "'" + strings.ReplaceAll(diskMount, "'", "'\"'\"'") + "'"
	return fmt.Sprintf(
		`echo "---LOAD---"; cat /proc/loadavg 2>/dev/null || uptime; `+
			`echo "---MEM---"; cat /proc/meminfo 2>/dev/null; `+
			`echo "---DISK---"; df -P %s 2>/dev/null; `+
			`echo "---UPTIME---"; cat /proc/uptime 2>/dev/null; `+
			`echo "---TEMP---"; for z in /sys/class/hwmon/hwmon*; do n=$(cat "$z/name" 2>/dev/null); t=$(cat "$z/temp1_input" 2>/dev/null); [ -n "$t" ] && echo "hwmon:$n:$t"; done; for z in /sys/class/thermal/thermal_zone*; do n=$(cat "$z/type" 2>/dev/null); t=$(cat "$z/temp" 2>/dev/null); [ -n "$t" ] && echo "tz:$n:$t"; done; `+
			`echo "---UNAME---"; uname -srm 2>/dev/null`,
		quotedMount,
	)
}

func parseSSHProbeOutput(raw string, cfg *config.SSHConfig) (SSHMetrics, error) {
	sections := splitSections(raw)
	var m SSHMetrics

	if cfg.ShouldCollectCPU() {
		loadSec := strings.TrimSpace(sections["LOAD"])
		if loadSec == "" {
			return m, fmt.Errorf("missing load output from ssh host")
		}
		load, err := parseLoadOutput(loadSec)
		if err != nil {
			return m, fmt.Errorf("parse remote load: %w", err)
		}
		m.Load1m = load
	}

	if cfg.ShouldCollectMemory() {
		memSec := strings.TrimSpace(sections["MEM"])
		if memSec == "" {
			return m, fmt.Errorf("missing /proc/meminfo output from ssh host")
		}
		memPct, err := parseMemInfoPct(memSec)
		if err != nil {
			return m, fmt.Errorf("parse remote memory: %w", err)
		}
		m.MemUsedPct = memPct
	}

	if cfg.ShouldCollectDisk() {
		diskSec := strings.TrimSpace(sections["DISK"])
		if diskSec == "" {
			return m, fmt.Errorf("missing df output from ssh host")
		}
		diskPct, err := parseDfPercent(diskSec)
		if err != nil {
			return m, fmt.Errorf("parse remote disk: %w", err)
		}
		m.DiskUsedPct = diskPct
	}

	if upSec := strings.TrimSpace(sections["UPTIME"]); upSec != "" {
		fields := strings.Fields(upSec)
		if len(fields) > 0 {
			if up, err := strconv.ParseFloat(fields[0], 64); err == nil {
				m.UptimeSec = up
			}
		}
	}

	if tempSec := strings.TrimSpace(sections["TEMP"]); tempSec != "" {
		if tc, sensor, ok := parseThermalReadings(tempSec); ok {
			m.TempC = tc
			m.TempSensor = sensor
			m.HasTemp = true
		}
	}

	if unameSec := strings.TrimSpace(sections["UNAME"]); unameSec != "" {
		m.OSInfo = unameSec
	}

	return m, nil
}

func splitSections(raw string) map[string]string {
	sections := make(map[string]string)
	var current string
	var buf strings.Builder

	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "---") && strings.HasSuffix(trimmed, "---") && len(trimmed) > 6 {
			if current != "" {
				sections[current] = buf.String()
				buf.Reset()
			}
			current = strings.Trim(trimmed, "-")
			continue
		}
		if current != "" {
			buf.WriteString(line)
			buf.WriteByte('\n')
		}
	}
	if current != "" {
		sections[current] = buf.String()
	}
	return sections
}

func parseLoadOutput(raw string) (float64, error) {
	// Standard /proc/loadavg: "0.42 0.38 0.30 1/245 12345"
	if !strings.Contains(raw, "load average") {
		fields := strings.Fields(raw)
		if len(fields) > 0 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				return v, nil
			}
		}
	}
	// Fallback: `uptime` output ("... load average: 0.42, 0.38, 0.30")
	if idx := strings.Index(raw, "load average:"); idx != -1 {
		rest := strings.TrimSpace(raw[idx+len("load average:"):])
		first := strings.Split(rest, ",")[0]
		return strconv.ParseFloat(strings.TrimSpace(first), 64)
	}
	return 0, fmt.Errorf("unrecognized load format %q", raw)
}

func parseDfPercent(raw string) (float64, error) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		fields := strings.Fields(lines[i])
		for _, f := range fields {
			if strings.HasSuffix(f, "%") {
				valStr := strings.TrimSuffix(f, "%")
				v, err := strconv.ParseFloat(valStr, 64)
				if err == nil {
					return v, nil
				}
			}
		}
	}
	return 0, fmt.Errorf("no percentage found in df output")
}

func elapsedMs(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000.0
}
