package daemon

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/alert"
	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
	"github.com/Tushar-CodeSpace/geckoo/internal/config"
	"github.com/Tushar-CodeSpace/geckoo/internal/storage"
)

func TestDaemonStreamsAndPersistsOverUnixSocket(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "geckoo.db")
	sockPath := filepath.Join(dir, "geckoo.sock")

	store, err := storage.Open(dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer store.Close()

	cfg := config.Config{
		Host: config.HostConfig{
			Name:          "daemon-host",
			CollectCPU:    true,
			CollectMemory: true,
			CollectDisk:   true,
			DiskMount:     "/",
		},
	}
	runner := collector.NewRunner(cfg)
	defer runner.Close()
	eng := alert.NewEngine(cfg, nil)

	srv := NewServer(cfg, "", sockPath, runner, eng, store)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Run(ctx, nil)
	}()

	var cli *Client
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c, err := Connect(ctx, sockPath)
		if err == nil {
			cli = c
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if cli == nil {
		t.Fatalf("failed to connect to daemon on %s", sockPath)
	}

	var mu sync.Mutex
	var events []StreamEvent
	subCtx, subCancel := context.WithCancel(ctx)
	defer subCancel()
	go cli.Subscribe(subCtx, func(ev StreamEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	mu.Lock()
	got := len(events)
	mu.Unlock()
	if got < 2 {
		t.Fatalf("expected >= 2 streamed events from daemon, got %d", got)
	}

	snap, err := cli.Snapshot(ctx)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if _, ok := snap.Latest["daemon-host"]; !ok {
		t.Fatalf("expected daemon-host in snapshot.Latest, got %+v", snap.Latest)
	}

	if err := cli.Burst(ctx, "daemon-host"); err != nil {
		t.Fatalf("Burst: %v", err)
	}

	hist, err := cli.History(ctx, "daemon-host", 10)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(hist) == 0 {
		t.Fatalf("expected stored history rows in SQLite via daemon")
	}

	subCancel()
	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("daemon Run returned error: %v", err)
	}
}
