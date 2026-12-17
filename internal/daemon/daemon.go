package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/alert"
	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
	"github.com/Tushar-CodeSpace/geckoo/internal/config"
	"github.com/Tushar-CodeSpace/geckoo/internal/storage"
)

// DefaultSocketPath is the primary Unix socket exposed by the background service.
const DefaultSocketPath = "/run/geckoo/geckoo.sock"

const (
	maxDaemonStream = 500
	maxDaemonAlerts = 200
)

// StreamEvent represents a single telemetry check update emitted by the daemon.
type StreamEvent struct {
	Result    collector.CheckResult `json:"result"`
	Alerts    []storage.AlertRecord `json:"alerts,omitempty"`
	UptimePct float64               `json:"uptime_pct,omitempty"`
	HasUptime bool                  `json:"has_uptime,omitempty"`
}

// Snapshot captures the daemon's current fleet state for attaching TUI clients.
type Snapshot struct {
	StartedAt   time.Time                        `json:"started_at"`
	ConfigPath  string                           `json:"config_path,omitempty"`
	TargetCount int                              `json:"target_count"`
	Latest      map[string]collector.CheckResult `json:"latest"`
	Uptimes     map[string]float64               `json:"uptimes"`
	Stream      []collector.CheckResult          `json:"stream"`
	Alerts      []storage.AlertRecord            `json:"alerts"`
}

// Server runs continuous target probing, alert delivery, SQLite persistence,
// and an HTTP-over-Unix-socket API for TUI attachment and CLI queries.
type Server struct {
	startedAt time.Time
	cfgPath   string
	sockPath  string
	store     *storage.Store

	mu          sync.RWMutex
	cfg         config.Config
	runner      *collector.Runner
	alertEng    *alert.Engine
	latest      map[string]collector.CheckResult
	uptimes     map[string]float64
	stream      []collector.CheckResult
	alerts      []storage.AlertRecord
	subscribers map[chan StreamEvent]struct{}
	runCtx      context.Context
	workerStop  context.CancelFunc
	workerWG    sync.WaitGroup
}

// NewServer creates a daemon Server configured with the provided runner, alerter, and store.
func NewServer(cfg config.Config, cfgPath, sockPath string, runner *collector.Runner, alertEng *alert.Engine, store *storage.Store) *Server {
	if sockPath == "" {
		sockPath = ResolveSocketPath()
	}
	return &Server{
		startedAt:   time.Now().UTC(),
		cfgPath:     cfgPath,
		sockPath:    sockPath,
		store:       store,
		cfg:         cfg,
		runner:      runner,
		alertEng:    alertEng,
		latest:      make(map[string]collector.CheckResult),
		uptimes:     make(map[string]float64),
		subscribers: make(map[chan StreamEvent]struct{}),
	}
}

// ResolveSocketPath returns the system daemon socket path, falling back to
// XDG_RUNTIME_DIR or /tmp if /run/geckoo is unavailable when running non-root.
func ResolveSocketPath() string {
	if v := strings.TrimSpace(os.Getenv("GECKOO_SOCKET")); v != "" {
		return v
	}
	return DefaultSocketPath
}

// Run starts continuous probes and listens on the Unix socket until ctx is cancelled.
func (s *Server) Run(ctx context.Context, reloadCh <-chan os.Signal) error {
	s.mu.Lock()
	s.runCtx = ctx
	s.mu.Unlock()
	s.seedFromStore(ctx)

	if err := s.ensureSocketDir(); err != nil {
		return err
	}
	if err := checkExistingSocket(s.sockPath); err != nil {
		return err
	}

	ln, err := net.Listen("unix", s.sockPath)
	if err != nil {
		return fmt.Errorf("listen unix %q: %w", s.sockPath, err)
	}
	// Allow local non-root geckoo TUI/CLI users to attach cleanly.
	_ = os.Chmod(s.sockPath, 0o666)
	defer func() {
		_ = ln.Close()
		_ = os.Remove(s.sockPath)
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", s.handleHealth)
	mux.HandleFunc("/api/snapshot", s.handleSnapshot)
	mux.HandleFunc("/api/stream", s.handleStream)
	mux.HandleFunc("/api/history", s.handleHistory)
	mux.HandleFunc("/api/alerts", s.handleAlerts)
	mux.HandleFunc("/api/burst", s.handleBurst)
	mux.HandleFunc("/api/sync", s.handleSync)

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	s.startWorkers(ctx)
	defer s.stopWorkers()

	srvErr := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			srvErr <- err
		}
		close(srvErr)
	}()

	pruneTicker := time.NewTicker(6 * time.Hour)
	defer pruneTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = srv.Shutdown(shutCtx)
			cancel()
			return nil
		case err := <-srvErr:
			return err
		case <-pruneTicker.C:
			if s.store != nil {
				s.mu.RLock()
				days := s.cfg.Storage.RetentionDays
				s.mu.RUnlock()
				if n, err := s.store.Prune(ctx, days); err != nil {
					log.Printf("[geckoo-daemon] prune error: %v", err)
				} else if n > 0 {
					log.Printf("[geckoo-daemon] pruned %d expired rows", n)
				}
			}
		case <-reloadCh:
			s.reloadFromDisk(ctx)
		}
	}
}

func (s *Server) ensureSocketDir() error {
	dir := filepath.Dir(s.sockPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create socket dir %q: %w", dir, err)
	}
	return nil
}

func checkExistingSocket(sockPath string) error {
	if _, err := os.Stat(sockPath); err != nil {
		return nil
	}
	conn, err := net.DialTimeout("unix", sockPath, 250*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return fmt.Errorf("daemon already listening on %s", sockPath)
	}
	if err := os.Remove(sockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale socket %q: %w", sockPath, err)
	}
	return nil
}

func (s *Server) reloadFromDisk(ctx context.Context) {
	if s.cfgPath == "" {
		return
	}
	newCfg, err := config.Load(s.cfgPath)
	if err != nil {
		log.Printf("[geckoo-daemon] reload skipped (%s): %v", s.cfgPath, err)
		return
	}
	newRunner := collector.NewRunner(newCfg)
	newAlert := alert.NewEngine(newCfg, nil)

	s.stopWorkers()
	s.mu.Lock()
	oldRunner := s.runner
	s.cfg = newCfg
	s.runner = newRunner
	s.alertEng = newAlert
	s.mu.Unlock()
	if oldRunner != nil {
		oldRunner.Close()
	}
	s.startWorkers(ctx)
	log.Printf("[geckoo-daemon] reloaded config %q (%d targets)", s.cfgPath, len(newRunner.Jobs()))
}

func (s *Server) seedFromStore(ctx context.Context) {
	if s.store == nil {
		return
	}
	prev, err := s.store.RecentChecks(ctx, "", 60)
	if err == nil {
		s.mu.Lock()
		for i := len(prev) - 1; i >= 0; i-- {
			res := collector.CheckResult{
				Timestamp:  prev[i].Timestamp,
				TargetName: prev[i].TargetName,
				TargetType: prev[i].TargetType,
				Endpoint:   prev[i].Endpoint,
				Status:     prev[i].Status,
				LatencyMs:  prev[i].LatencyMs,
				Summary:    prev[i].Summary,
				Error:      prev[i].Error,
				Metrics:    prev[i].Metrics,
				Details:    prev[i].Details,
			}
			s.latest[res.TargetName] = res
			s.stream = append(s.stream, res)
		}
		since := time.Now().UTC().Add(-24 * time.Hour)
		for name := range s.latest {
			if st, err := s.store.TargetStats(ctx, name, since); err == nil && st.TotalChecks > 0 {
				s.uptimes[name] = st.UptimePct
			}
		}
		s.mu.Unlock()
	}
	if al, err := s.store.RecentAlerts(ctx, 40); err == nil {
		s.mu.Lock()
		s.alerts = append([]storage.AlertRecord(nil), al...)
		s.mu.Unlock()
	}
}

func (s *Server) startWorkers(parentCtx context.Context) {
	workerCtx, cancel := context.WithCancel(parentCtx)
	s.mu.Lock()
	s.workerStop = cancel
	runner := s.runner
	s.mu.Unlock()

	if runner == nil {
		return
	}
	for _, job := range runner.Jobs() {
		j := job
		s.workerWG.Add(1)
		go func() {
			defer s.workerWG.Done()
			s.runTargetLoop(workerCtx, j)
		}()
	}
}

func (s *Server) stopWorkers() {
	s.mu.RLock()
	cancel := s.workerStop
	s.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	s.workerWG.Wait()
}

func (s *Server) runTargetLoop(ctx context.Context, job collector.CheckJob) {
	var lastSaved time.Time
	var lastStatus collector.Status
	for {
		if ctx.Err() != nil {
			return
		}
		res := job.Run(ctx)
		if ctx.Err() != nil {
			return
		}
		s.recordAndBroadcast(ctx, res, &lastSaved, &lastStatus, false)

		select {
		case <-time.After(150 * time.Millisecond):
		case <-ctx.Done():
			return
		}
	}
}

func (s *Server) recordAndBroadcast(ctx context.Context, res collector.CheckResult, lastSaved *time.Time, lastStatus *collector.Status, forceSave bool) {
	s.mu.RLock()
	alertEng := s.alertEng
	s.mu.RUnlock()

	var newAlerts []storage.AlertRecord
	var fired []alert.Event
	if alertEng != nil {
		fired = alertEng.Evaluate(ctx, []collector.CheckResult{res})
		for _, evt := range fired {
			al := storage.AlertRecord{
				Timestamp:  evt.Timestamp,
				TargetName: evt.TargetName,
				Severity:   string(evt.Severity),
				Rule:       evt.Rule,
				Message:    evt.Message,
				Delivered:  evt.Delivered,
			}
			newAlerts = append(newAlerts, al)
			log.Printf("[geckoo-daemon] [alert:%s] %s — %s", strings.ToUpper(string(evt.Severity)), evt.TargetName, evt.Message)
		}
	}

	var upPct float64
	var hasUp bool
	now := time.Now().UTC()

	shouldSave := forceSave || len(fired) > 0 || (lastSaved == nil || now.Sub(*lastSaved) >= time.Second) || (lastStatus == nil || res.Status != *lastStatus)
	if s.store != nil && shouldSave {
		if err := s.store.SaveResults(ctx, []collector.CheckResult{res}); err != nil {
			log.Printf("[geckoo-daemon] sqlite save error: %v", err)
		}
		for _, al := range newAlerts {
			if err := s.store.SaveAlert(ctx, al); err != nil {
				log.Printf("[geckoo-daemon] sqlite save alert error: %v", err)
			}
		}
		if st, err := s.store.TargetStats(ctx, res.TargetName, now.Add(-24*time.Hour)); err == nil && st.TotalChecks > 0 {
			upPct = st.UptimePct
			hasUp = true
		}
		if lastSaved != nil {
			*lastSaved = now
		}
		if lastStatus != nil {
			*lastStatus = res.Status
		}
	}

	evt := StreamEvent{
		Result:    res,
		Alerts:    newAlerts,
		UptimePct: upPct,
		HasUptime: hasUp,
	}

	s.mu.Lock()
	s.latest[res.TargetName] = res
	if hasUp {
		s.uptimes[res.TargetName] = upPct
	}
	s.stream = append(s.stream, res)
	if len(s.stream) > maxDaemonStream {
		s.stream = append([]collector.CheckResult(nil), s.stream[len(s.stream)-maxDaemonStream:]...)
	}
	if len(newAlerts) > 0 {
		s.alerts = append(append([]storage.AlertRecord(nil), newAlerts...), s.alerts...)
		if len(s.alerts) > maxDaemonAlerts {
			s.alerts = s.alerts[:maxDaemonAlerts]
		}
	}
	subs := make([]chan StreamEvent, 0, len(s.subscribers))
	for ch := range s.subscribers {
		subs = append(subs, ch)
	}
	s.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- evt:
		default:
		}
	}
}

func (s *Server) snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	latest := make(map[string]collector.CheckResult, len(s.latest))
	for k, v := range s.latest {
		latest[k] = v
	}
	uptimes := make(map[string]float64, len(s.uptimes))
	for k, v := range s.uptimes {
		uptimes[k] = v
	}
	stream := append([]collector.CheckResult(nil), s.stream...)
	alerts := append([]storage.AlertRecord(nil), s.alerts...)
	targetCount := len(latest)
	if s.runner != nil {
		targetCount = len(s.runner.Jobs())
	}

	return Snapshot{
		StartedAt:   s.startedAt,
		ConfigPath:  s.cfgPath,
		TargetCount: targetCount,
		Latest:      latest,
		Uptimes:     uptimes,
		Stream:      stream,
		Alerts:      alerts,
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "started_at": s.startedAt})
}

func (s *Server) handleSnapshot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.snapshot())
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")

	ch := make(chan StreamEvent, 64)
	s.mu.Lock()
	s.subscribers[ch] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subscribers, ch)
		s.mu.Unlock()
	}()

	flusher.Flush()
	enc := json.NewEncoder(w)
	for {
		select {
		case <-r.Context().Done():
			return
		case evt := <-ch:
			if err := enc.Encode(evt); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	limit := 30
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}

	if s.store != nil {
		logs, err := s.store.RecentChecks(r.Context(), target, limit)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, logs)
		return
	}

	s.mu.RLock()
	stream := append([]collector.CheckResult(nil), s.stream...)
	s.mu.RUnlock()

	out := make([]storage.CheckLog, 0, min(limit, len(stream)))
	for i := len(stream) - 1; i >= 0 && len(out) < limit; i-- {
		ev := stream[i]
		if target != "" && ev.TargetName != target {
			continue
		}
		out = append(out, storage.CheckLog{
			Timestamp:  ev.Timestamp,
			TargetName: ev.TargetName,
			TargetType: ev.TargetType,
			Endpoint:   ev.Endpoint,
			Status:     ev.Status,
			LatencyMs:  ev.LatencyMs,
			Summary:    ev.Summary,
			Error:      ev.Error,
			Metrics:    ev.Metrics,
			Details:    ev.Details,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	limit := 30
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}

	if s.store != nil {
		alerts, err := s.store.RecentAlerts(r.Context(), limit)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, alerts)
		return
	}

	s.mu.RLock()
	alerts := append([]storage.AlertRecord(nil), s.alerts...)
	s.mu.RUnlock()
	if len(alerts) > limit {
		alerts = alerts[:limit]
	}
	writeJSON(w, http.StatusOK, alerts)
}

func (s *Server) handleBurst(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	target := strings.TrimSpace(r.URL.Query().Get("target"))
	if target == "" {
		http.Error(w, "target is required", http.StatusBadRequest)
		return
	}

	s.mu.RLock()
	runner := s.runner
	s.mu.RUnlock()
	if runner == nil {
		http.Error(w, "runner unavailable", http.StatusServiceUnavailable)
		return
	}

	var matched *collector.CheckJob
	for _, j := range runner.Jobs() {
		if j.Name == target {
			jj := j
			matched = &jj
			break
		}
	}
	if matched == nil {
		http.Error(w, "target not found", http.StatusNotFound)
		return
	}

	s.mu.RLock()
	baseCtx := s.runCtx
	s.mu.RUnlock()
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	s.workerWG.Add(1)
	go func(job collector.CheckJob) {
		defer s.workerWG.Done()
		ctx, cancel := context.WithTimeout(baseCtx, 30*time.Second)
		defer cancel()
		for i := 0; i < 5; i++ {
			if ctx.Err() != nil {
				return
			}
			res := job.Run(ctx)
			if ctx.Err() != nil {
				return
			}
			s.recordAndBroadcast(ctx, res, nil, nil, i == 4)
			select {
			case <-time.After(35 * time.Millisecond):
			case <-ctx.Done():
				return
			}
		}
	}(*matched)

	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "target": target})
}

func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.RLock()
	runner := s.runner
	s.mu.RUnlock()
	if runner == nil {
		http.Error(w, "runner unavailable", http.StatusServiceUnavailable)
		return
	}

	s.mu.RLock()
	baseCtx := s.runCtx
	s.mu.RUnlock()
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	s.workerWG.Add(1)
	go func() {
		defer s.workerWG.Done()
		ctx, cancel := context.WithTimeout(baseCtx, 30*time.Second)
		defer cancel()
		results := runner.RunAll(ctx)
		if ctx.Err() != nil {
			return
		}
		for _, res := range results {
			s.recordAndBroadcast(ctx, res, nil, nil, true)
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
