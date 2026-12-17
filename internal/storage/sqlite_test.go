package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
)

func TestStoreSaveQueryAndPrune(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "geckoo_test.db")
	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() failed: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	now := time.Now().UTC()

	results := []collector.CheckResult{
		{
			Timestamp:  now.Add(-2 * time.Minute),
			TargetName: "web-01",
			TargetType: "http",
			Endpoint:   "https://example.com",
			Status:     collector.StatusUp,
			LatencyMs:  40,
			Summary:    "HTTP 200 (40ms)",
			Metrics:    map[string]float64{"http_status": 200},
		},
		{
			Timestamp:  now.Add(-1 * time.Minute),
			TargetName: "web-01",
			TargetType: "http",
			Endpoint:   "https://example.com",
			Status:     collector.StatusDown,
			LatencyMs:  500,
			Summary:    "HTTP 503",
			Error:      "unexpected HTTP status 503",
		},
	}

	if err := store.SaveResults(ctx, results); err != nil {
		t.Fatalf("SaveResults() failed: %v", err)
	}

	logs, err := store.RecentChecks(ctx, "web-01", 10)
	if err != nil {
		t.Fatalf("RecentChecks() failed: %v", err)
	}
	if len(logs) != 2 {
		t.Fatalf("expected 2 logs, got %d", len(logs))
	}
	if logs[0].Status != collector.StatusDown {
		t.Fatalf("expected most recent check first (down), got %s", logs[0].Status)
	}

	stats, err := store.TargetStats(ctx, "web-01", now.Add(-1*time.Hour))
	if err != nil {
		t.Fatalf("TargetStats() failed: %v", err)
	}
	if stats.TotalChecks != 2 || stats.UpChecks != 1 || stats.UptimePct != 50.0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	if err := store.SaveAlert(ctx, AlertRecord{
		Timestamp:  now,
		TargetName: "web-01",
		Severity:   "critical",
		Rule:       "availability",
		Message:    "web-01 is DOWN",
		Delivered:  true,
	}); err != nil {
		t.Fatalf("SaveAlert() failed: %v", err)
	}

	alerts, err := store.RecentAlerts(ctx, 10)
	if err != nil || len(alerts) != 1 {
		t.Fatalf("expected 1 alert, got %d (err=%v)", len(alerts), err)
	}

	// Insert an old row and prune with retention=7 days.
	old := []collector.CheckResult{
		{
			Timestamp:  now.AddDate(0, 0, -10),
			TargetName: "old-node",
			TargetType: "tcp",
			Endpoint:   "10.0.0.2:22",
			Status:     collector.StatusUp,
			LatencyMs:  5,
			Summary:    "TCP open",
		},
	}
	if err := store.SaveResults(ctx, old); err != nil {
		t.Fatal(err)
	}
	pruned, err := store.Prune(ctx, 7)
	if err != nil {
		t.Fatalf("Prune() failed: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("expected 1 pruned row, got %d", pruned)
	}
}
