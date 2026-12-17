package collector

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/config"
)

// HostMetrics represents one point-in-time health snapshot of this host.
type HostMetrics struct {
	Timestamp   time.Time `json:"timestamp"`
	Name        string    `json:"name"`
	Load1m      float64   `json:"load_1m"`
	MemUsedPct  float64   `json:"mem_used_pct"`
	DiskUsedPct float64   `json:"disk_used_pct"`
	UptimeSec   float64   `json:"uptime_sec"`
	TempC       float64   `json:"temp_c,omitempty"`
	TempSensor  string    `json:"temp_sensor,omitempty"`
	HasTemp     bool      `json:"-"`
}

// CollectHost gathers enabled system metrics for the local machine.
func CollectHost(cfg config.HostConfig) (HostMetrics, error) {
	m := HostMetrics{
		Timestamp: time.Now(),
		Name:      cfg.Name,
	}

	if cfg.CollectCPU {
		load, err := readLoad1m()
		if err != nil {
			return m, fmt.Errorf("collect cpu load: %w", err)
		}
		m.Load1m = load
	}

	if cfg.CollectMemory {
		memPct, err := readMemoryPct()
		if err != nil {
			return m, fmt.Errorf("collect memory: %w", err)
		}
		m.MemUsedPct = memPct
	}

	if cfg.CollectDisk {
		diskPct, err := readDiskPct(cfg.DiskMount)
		if err != nil {
			return m, fmt.Errorf("collect disk: %w", err)
		}
		m.DiskUsedPct = diskPct
	}

	if up, err := readUptimeSec(); err == nil {
		m.UptimeSec = up
	}

	if tempC, sensor, ok := readLocalTempC(); ok {
		m.TempC = tempC
		m.TempSensor = sensor
		m.HasTemp = true
	}

	return m, nil
}

// CheckHost collects local host metrics and returns a unified CheckResult.
func CheckHost(cfg config.HostConfig) CheckResult {
	start := time.Now()
	res := newResult(cfg.Name, "local", "localhost", nil)

	m, err := CollectHost(cfg)
	res.LatencyMs = float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		res.Status = StatusDown
		res.Error = err.Error()
		res.Summary = err.Error()
		return res
	}

	var parts []string
	if cfg.CollectCPU {
		res.Metrics["load_1m"] = m.Load1m
		parts = append(parts, fmt.Sprintf("Load %.2f", m.Load1m))
	}
	if cfg.CollectMemory {
		res.Metrics["mem_used_pct"] = m.MemUsedPct
		parts = append(parts, fmt.Sprintf("RAM %.1f%%", m.MemUsedPct))
	}
	if cfg.CollectDisk {
		res.Metrics["disk_used_pct"] = m.DiskUsedPct
		parts = append(parts, fmt.Sprintf("Disk(%s) %.1f%%", cfg.DiskMount, m.DiskUsedPct))
	}
	if m.HasTemp {
		res.Metrics["temp_c"] = m.TempC
		if m.TempSensor != "" {
			res.Details["thermal_sensor"] = m.TempSensor
		}
		parts = append(parts, fmt.Sprintf("Temp %.1f°C", m.TempC))
	}
	if m.UptimeSec > 0 {
		res.Metrics["uptime_sec"] = m.UptimeSec
		res.Details["uptime"] = formatDurationSec(m.UptimeSec)
	}
	res.Summary = strings.Join(parts, " | ")
	return res
}

func readLoad1m() (float64, error) {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, fmt.Errorf("empty /proc/loadavg")
	}
	return strconv.ParseFloat(fields[0], 64)
}

func readMemoryPct() (float64, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	return parseMemInfoPct(string(data))
}

func parseMemInfoPct(raw string) (float64, error) {
	var total, available float64
	var hasAvailable bool
	var free, buffers, cached float64

	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total, _ = strconv.ParseFloat(fields[1], 64)
		case "MemAvailable:":
			available, _ = strconv.ParseFloat(fields[1], 64)
			hasAvailable = true
		case "MemFree:":
			free, _ = strconv.ParseFloat(fields[1], 64)
		case "Buffers:":
			buffers, _ = strconv.ParseFloat(fields[1], 64)
		case "Cached:":
			cached, _ = strconv.ParseFloat(fields[1], 64)
		}
	}

	if total <= 0 {
		return 0, fmt.Errorf("invalid MemTotal value")
	}
	if !hasAvailable {
		available = free + buffers + cached
	}
	return ((total - available) / total) * 100, nil
}

func readDiskPct(mount string) (float64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(mount, &stat); err != nil {
		return 0, err
	}

	total := float64(stat.Blocks) * float64(stat.Bsize)
	free := float64(stat.Bavail) * float64(stat.Bsize)
	if total <= 0 {
		return 0, nil
	}
	return ((total - free) / total) * 100, nil
}

func readUptimeSec() (float64, error) {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, fmt.Errorf("empty /proc/uptime")
	}
	return strconv.ParseFloat(fields[0], 64)
}

func readLocalTempC() (float64, string, bool) {
	var lines []string
	if dirs, err := filepath.Glob("/sys/class/hwmon/hwmon*"); err == nil {
		for _, dir := range dirs {
			nameB, _ := os.ReadFile(filepath.Join(dir, "name"))
			tempB, err := os.ReadFile(filepath.Join(dir, "temp1_input"))
			if err != nil {
				continue
			}
			lines = append(lines, fmt.Sprintf("hwmon:%s:%s", strings.TrimSpace(string(nameB)), strings.TrimSpace(string(tempB))))
		}
	}
	if dirs, err := filepath.Glob("/sys/class/thermal/thermal_zone*"); err == nil {
		for _, dir := range dirs {
			typeB, _ := os.ReadFile(filepath.Join(dir, "type"))
			tempB, err := os.ReadFile(filepath.Join(dir, "temp"))
			if err != nil {
				continue
			}
			lines = append(lines, fmt.Sprintf("tz:%s:%s", strings.TrimSpace(string(typeB)), strings.TrimSpace(string(tempB))))
		}
	}
	return parseThermalReadings(strings.Join(lines, "\n"))
}

// parseThermalReadings picks the highest-priority valid temperature (°C) from
// "kind:sensor:millidegrees" lines, preferring CPU package sensors over ACPI/NVMe.
func parseThermalReadings(raw string) (float64, string, bool) {
	bestPriority := -1
	bestTemp := 0.0
	bestSensor := ""

	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		sensor := strings.TrimSpace(parts[1])
		milli, err := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		if err != nil {
			continue
		}
		c := milli
		if c > 200 || c < -200 {
			c = milli / 1000.0
		}
		if c <= 0 || c >= 150 {
			continue
		}

		prio := thermalSensorPriority(sensor)
		if prio > bestPriority || (prio == bestPriority && c > bestTemp) {
			bestPriority = prio
			bestTemp = c
			bestSensor = sensor
		}
	}

	if bestPriority < 0 {
		return 0, "", false
	}
	return bestTemp, bestSensor, true
}

func thermalSensorPriority(name string) int {
	n := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(n, "k10temp"), strings.Contains(n, "coretemp"), strings.Contains(n, "zenpower"),
		strings.Contains(n, "x86_pkg_temp"), strings.Contains(n, "cpu_thermal"), strings.Contains(n, "tctl"):
		return 3
	case strings.Contains(n, "soc"), strings.Contains(n, "amdgpu"), strings.Contains(n, "gpu"):
		return 2
	case strings.Contains(n, "acpitz"):
		return 1
	default:
		return 0
	}
}

func formatDurationSec(sec float64) string {
	d := time.Duration(sec) * time.Second
	days := d / (24 * time.Hour)
	d -= days * 24 * time.Hour
	hours := d / time.Hour
	d -= hours * time.Hour
	mins := d / time.Minute
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, mins)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dm", mins)
}
