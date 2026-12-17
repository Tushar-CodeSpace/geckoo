package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
	"github.com/Tushar-CodeSpace/geckoo/internal/config"
)

type captureDispatcher struct {
	mu     sync.Mutex
	events []Event
}

func (c *captureDispatcher) Send(_ context.Context, evt Event) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, evt)
	return nil
}

func TestAlertCooldownAndRecovery(t *testing.T) {
	cfg := config.Config{
		Host: config.HostConfig{
			Name: "db-01",
			Thresholds: config.ThresholdConfig{
				MemPctWarn: 80,
				MemPctCrit: 95,
			},
		},
		Alerts: config.AlertsConfig{
			CooldownSeconds: 300,
		},
	}

	disp := &captureDispatcher{}
	eng := NewEngine(cfg, disp)
	ctx := context.Background()

	// 1. Breach warning threshold -> fires warning and marks StatusWarn.
	res1 := []collector.CheckResult{
		{
			TargetName: "db-01",
			TargetType: "local",
			Endpoint:   "localhost",
			Status:     collector.StatusUp,
			Metrics:    map[string]float64{"mem_used_pct": 85},
			Summary:    "RAM 85.0%",
		},
	}
	evts1 := eng.Evaluate(ctx, res1)
	if len(evts1) != 1 || evts1[0].Severity != SeverityWarning {
		t.Fatalf("expected 1 warning event, got %+v", evts1)
	}
	if res1[0].Status != collector.StatusWarn {
		t.Fatalf("expected result status upgraded to warn, got %s", res1[0].Status)
	}

	// 2. Same warning within cooldown -> deduplicated (0 events).
	res2 := []collector.CheckResult{
		{
			TargetName: "db-01",
			TargetType: "local",
			Endpoint:   "localhost",
			Status:     collector.StatusUp,
			Metrics:    map[string]float64{"mem_used_pct": 88},
			Summary:    "RAM 88.0%",
		},
	}
	evts2 := eng.Evaluate(ctx, res2)
	if len(evts2) != 0 {
		t.Fatalf("expected cooldown to suppress duplicate warning, got %+v", evts2)
	}

	// 3. Escalation warning -> critical bypasses cooldown.
	res3 := []collector.CheckResult{
		{
			TargetName: "db-01",
			TargetType: "local",
			Endpoint:   "localhost",
			Status:     collector.StatusUp,
			Metrics:    map[string]float64{"mem_used_pct": 97},
			Summary:    "RAM 97.0%",
		},
	}
	evts3 := eng.Evaluate(ctx, res3)
	if len(evts3) != 1 || evts3[0].Severity != SeverityCritical {
		t.Fatalf("expected escalation to critical, got %+v", evts3)
	}

	// 4. Recovery -> fires recovery alert.
	res4 := []collector.CheckResult{
		{
			TargetName: "db-01",
			TargetType: "local",
			Endpoint:   "localhost",
			Status:     collector.StatusUp,
			Metrics:    map[string]float64{"mem_used_pct": 45},
			Summary:    "RAM 45.0%",
		},
	}
	evts4 := eng.Evaluate(ctx, res4)
	if len(evts4) != 1 || evts4[0].Severity != SeverityRecovery {
		t.Fatalf("expected 1 recovery event, got %+v", evts4)
	}
}

func TestWebhookDispatcherFormats(t *testing.T) {
	var received []map[string]any
	var mu sync.Mutex

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		received = append(received, body)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	disp := NewWebhookDispatcher([]config.WebhookConfig{
		{Name: "generic", Type: "generic", URL: srv.URL, MinSeverity: "warning"},
		{Name: "slack", Type: "slack", URL: srv.URL, MinSeverity: "warning"},
		{Name: "discord", Type: "discord", URL: srv.URL, MinSeverity: "critical"},
	})

	err := disp.Send(context.Background(), Event{
		TargetName: "api",
		TargetType: "http",
		Endpoint:   "https://api.example.com",
		Severity:   SeverityWarning,
		Rule:       "latency_ms",
		Message:    "high latency",
	})
	if err != nil {
		t.Fatalf("Send() returned error: %v", err)
	}

	// Discord had min_severity=critical, so only 2 webhooks should receive the warning.
	if len(received) != 2 {
		t.Fatalf("expected 2 webhook deliveries, got %d", len(received))
	}
}
