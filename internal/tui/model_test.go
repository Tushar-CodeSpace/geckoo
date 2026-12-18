package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/alert"
	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
	"github.com/Tushar-CodeSpace/geckoo/internal/config"
	"github.com/Tushar-CodeSpace/geckoo/internal/storage"

	"github.com/Tushar-CodeSpace/rtx"
	"github.com/Tushar-CodeSpace/rtx/term"
	"github.com/Tushar-CodeSpace/rtx/testkit"
)

func TestModelNavigationFilteringAndRender(t *testing.T) {
	cfg := config.Config{PollIntervalSeconds: 10}
	runner := collector.NewRunner(cfg)
	defer runner.Close()
	eng := alert.NewEngine(cfg, nil)

	now := time.Now().UTC()
	initial := []collector.CheckResult{
		{
			Timestamp:  now,
			TargetName: "geckoo-host",
			TargetType: "local",
			Endpoint:   "localhost",
			Status:     collector.StatusUp,
			LatencyMs:  0.4,
			Summary:    "Load 0.42 | RAM 40.0%",
			Metrics: map[string]float64{
				"load_1m":       0.42,
				"mem_used_pct":  40.0,
				"disk_used_pct": 62.5,
				"temp_c":        53.4,
			},
		},
		{
			Timestamp:  now,
			TargetName: "sorter-01",
			TargetType: "tcp",
			Endpoint:   "127.0.0.1:8080",
			Status:     collector.StatusDown,
			LatencyMs:  12.5,
			Summary:    "connection refused",
			Error:      "connection refused",
		},
	}

	root := NewRootNode(AppProps{
		Ctx:             context.Background(),
		Cfg:             cfg,
		Version:         "0.9.1",
		Runner:          runner,
		AlertEng:        eng,
		InitialResults:  initial,
		DisableAutoPoll: true,
	})

	h := testkit.Mount(root, 140, 42, rtx.WithTabFocus(false))
	defer h.Close()

	if err := h.WaitFor(time.Second, func(view string) bool {
		for _, want := range []string{
			"GECKOO",
			"F1:OVERVIEW",
			"F2:MATRIX",
			"F3:ALERTS",
			"F4:TOPO",
			"FLEET PULSE & SLA",
			"FLEET SLA",
			"HEAT",
			"P50:",
			"P95:",
			"VITALS :: geckoo-host",
			"LATENCY :: geckoo-host",
			"SIG:",
			"JITTER:",
			"ANOMALY:",
			"RAM",
			"DISK",
			"53.4°C",
			"[1] MONITORED TARGETS (2)",
			"ST TARGET",
			"PROTO STATUS   LATENCY WAVE    UP24H",
			"[2] TARGET :: geckoo-host",
			"[3] TELEMETRY STREAM (ALL)",
			"TIME     TARGET        PROTO STATUS   LATENCY DETAIL",
			"THEME:PitchGreen",
		} {
			if !strings.Contains(view, want) {
				return false
			}
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}

	// Cycle theme with 'c'.
	h.PressRune('c')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "THEME:TokyoNight")
	}); err != nil {
		t.Fatal(err)
	}

	// Pause/resume polling with 'p'.
	h.PressRune('p')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "PAUSED")
	}); err != nil {
		t.Fatal(err)
	}
	h.PressRune('p')

	// Cycle sort with 's' -> SEVERITY puts OFFLINE sorter-01 at index 0.
	h.PressRune('s')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "SORT:SEVERITY") &&
			strings.Contains(view, "[2] TARGET :: sorter-01")
	}); err != nil {
		t.Fatal(err)
	}

	// Switch to Fleet Matrix (F2), Alert Center (F3), Topology (F4), and Command Palette.
	h.PressKey(term.KeyF2)
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "FLEET TELEMETRY MATRIX")
	}); err != nil {
		t.Fatal(err)
	}

	h.PressKey(term.KeyF3)
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "CRITICAL ALERTS") &&
			strings.Contains(view, "ALERT INCIDENT LOG")
	}); err != nil {
		t.Fatal(err)
	}

	h.PressKey(term.KeyF4)
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "LOCAL (1/1 UP)") &&
			strings.Contains(view, "TCP (0/1 UP)")
	}); err != nil {
		t.Fatal(err)
	}

	// Open Command Palette via ':' and jump back to Overview.
	h.PressRune(':')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "COMMAND PALETTE")
	}); err != nil {
		t.Fatal(err)
	}
	h.TypeText("overview")
	h.PressKey(term.KeyEnter)
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "[1] MONITORED TARGETS (2)")
	}); err != nil {
		t.Fatal(err)
	}

	// Pin stream to sorter-01 (already selected via severity sort).
	h.PressKey(term.KeyEnter)
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "TARGET=sorter-01 (pinned)") &&
			strings.Contains(view, "[3] TELEMETRY STREAM (sorter-01)")
	}); err != nil {
		t.Fatal(err)
	}

	// Open Deep Target Inspector modal with 'i' and close with Esc.
	h.PressRune('i')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "TARGET INSPECTOR :: sorter-01") &&
			strings.Contains(view, "LATEST JSON PAYLOAD")
	}); err != nil {
		t.Fatal(err)
	}
	h.PressKey(term.KeyEscape)
	if err := h.WaitFor(time.Second, func(view string) bool {
		return !strings.Contains(view, "TARGET INSPECTOR :: sorter-01")
	}); err != nil {
		t.Fatal(err)
	}

	// Toggle JSON view in telemetry stream.
	h.PressRune('t')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, `"target":"sorter-01"`)
	}); err != nil {
		t.Fatal(err)
	}

	// Toggle HEX packet-sniffer stream with 'w'.
	h.PressRune('w')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "0x000") && strings.Contains(view, "| FF ")
	}); err != nil {
		t.Fatal(err)
	}

	// Toggle threshold overlay with 'v'.
	h.PressRune('v')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "THRESHOLDS ::")
	}); err != nil {
		t.Fatal(err)
	}

	// Trigger 5x burst probe on selected host with 'g'.
	h.PressRune('g')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "BURST 5x sorter-01")
	}); err != nil {
		t.Fatal(err)
	}

	// Toggle Issues-Only view with 'e'.
	h.PressRune('e')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "[1] ISSUES ONLY (1/2)") &&
			strings.Contains(view, "ISSUES ONLY")
	}); err != nil {
		t.Fatal(err)
	}
	h.PressRune('e')

	// Filter for "tcp".
	h.PressRune('/')
	h.TypeText("tcp")
	h.PressKey(term.KeyEnter)
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "[1] MONITORED TARGETS (1)")
	}); err != nil {
		t.Fatal(err)
	}

	// Toggle Help modal with '?' and close with Esc.
	h.PressRune('?')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "GECKOO NOC KEYBINDINGS")
	}); err != nil {
		t.Fatal(err)
	}
	h.PressKey(term.KeyEscape)
	if err := h.WaitFor(time.Second, func(view string) bool {
		return !strings.Contains(view, "GECKOO NOC KEYBINDINGS")
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRealtimeStreamingWithoutInterval(t *testing.T) {
	// Even with PollIntervalSeconds=60, TUI streams host telemetry continuously in real time.
	cfg := config.Config{
		PollIntervalSeconds: 60,
		Host: config.HostConfig{
			Name:          "rt-host",
			CollectCPU:    true,
			CollectMemory: true,
			CollectDisk:   true,
			DiskMount:     "/",
		},
	}
	runner := collector.NewRunner(cfg)
	defer runner.Close()
	eng := alert.NewEngine(cfg, nil)

	root := NewRootNode(AppProps{
		Ctx:      context.Background(),
		Cfg:      cfg,
		Version:  "0.9.1",
		Runner:   runner,
		AlertEng: eng,
	})

	h := testkit.Mount(root, 136, 36, rtx.WithTabFocus(false))
	defer h.Close()

	if err := h.WaitFor(1500*time.Millisecond, func(view string) bool {
		return strings.Contains(view, "● LIVE") &&
			strings.Contains(view, "rt-host") &&
			(strings.Contains(view, "Events: 2") || strings.Contains(view, "Events: 3") || strings.Contains(view, "Events: 4"))
	}); err != nil {
		t.Fatal(err)
	}

	// Pause live streaming with 'p'.
	h.PressRune('p')
	if err := h.WaitFor(time.Second, func(view string) bool {
		return strings.Contains(view, "PAUSED")
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMetricSamplesAndSeededHistory(t *testing.T) {
	// Newest-first history entries
	hist := []storage.CheckLog{
		{LatencyMs: 20, Metrics: map[string]float64{"load_1m": 3.0, "mem_used_pct": 80.0}},
		{LatencyMs: 10, Metrics: map[string]float64{"load_1m": 2.0, "mem_used_pct": 50.0}},
		{LatencyMs: 30, Metrics: map[string]float64{"load_1m": 1.0, "mem_used_pct": 70.0}},
	}

	gotLoad := metricSamples(hist, "load_1m", 0, 10)
	if !reflect.DeepEqual(gotLoad, []float64{1.0, 2.0, 3.0}) {
		t.Fatalf("expected chronological load_1m [1 2 3], got %v", gotLoad)
	}
	gotMem := metricSamples(hist, "mem_used_pct", 0, 10)
	if !reflect.DeepEqual(gotMem, []float64{70.0, 50.0, 80.0}) {
		t.Fatalf("expected chronological mem_used_pct [70 50 80], got %v", gotMem)
	}
	gotMissing := metricSamples(hist, "temp_c", 44.5, 10)
	if !reflect.DeepEqual(gotMissing, []float64{44.5}) {
		t.Fatalf("expected fallback [44.5], got %v", gotMissing)
	}

	// Verify actSeedLoaded populates per-target history in newest-first order from oldest-first seeded stream.
	state := dashboardState{
		uptimes: make(map[string]float64),
		history: make(map[string][]storage.CheckLog),
	}
	seeded := []collector.CheckResult{
		{TargetName: "node-a", LatencyMs: 10, Metrics: map[string]float64{"load_1m": 1.0, "mem_used_pct": 90.0}},
		{TargetName: "node-a", LatencyMs: 50, Metrics: map[string]float64{"load_1m": 2.0, "mem_used_pct": 30.0}},
		{TargetName: "node-a", LatencyMs: 20, Metrics: map[string]float64{"load_1m": 3.0, "mem_used_pct": 60.0}},
	}
	state = dashboardReducer(state, actSeedLoaded{res: pollResult{seeded: seeded}})
	if len(state.history["node-a"]) != 3 {
		t.Fatalf("expected 3 seeded history entries, got %d", len(state.history["node-a"]))
	}
	if got := metricSamples(state.history["node-a"], "load_1m", 0, 10); !reflect.DeepEqual(got, []float64{1.0, 2.0, 3.0}) {
		t.Fatalf("expected seeded load_1m [1 2 3], got %v", got)
	}
	if got := metricSamples(state.history["node-a"], "mem_used_pct", 0, 10); !reflect.DeepEqual(got, []float64{90.0, 30.0, 60.0}) {
		t.Fatalf("expected seeded mem_used_pct [90 30 60], got %v", got)
	}
}
