package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
	_ "modernc.org/sqlite"
)

// Store persists check history and alert events in SQLite.
type Store struct {
	db *sql.DB
}

// CheckLog represents a stored check run row.
type CheckLog struct {
	ID         int64              `json:"id"`
	Timestamp  time.Time          `json:"timestamp"`
	TargetName string             `json:"target_name"`
	TargetType string             `json:"target_type"`
	Endpoint   string             `json:"endpoint"`
	Status     collector.Status   `json:"status"`
	LatencyMs  float64            `json:"latency_ms"`
	Summary    string             `json:"summary"`
	Error      string             `json:"error,omitempty"`
	Metrics    map[string]float64 `json:"metrics,omitempty"`
	Details    map[string]string  `json:"details,omitempty"`
}

// AlertRecord represents a stored alert notification event.
type AlertRecord struct {
	ID         int64     `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	TargetName string    `json:"target_name"`
	Severity   string    `json:"severity"`
	Rule       string    `json:"rule"`
	Message    string    `json:"message"`
	Delivered  bool      `json:"delivered"`
}

// TargetSummary holds aggregated uptime and latency statistics for a target.
type TargetSummary struct {
	TargetName   string  `json:"target_name"`
	TotalChecks  int     `json:"total_checks"`
	UpChecks     int     `json:"up_checks"`
	UptimePct    float64 `json:"uptime_pct"`
	AvgLatencyMs float64 `json:"avg_latency_ms"`
	MaxLatencyMs float64 `json:"max_latency_ms"`
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS check_runs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	target_name TEXT NOT NULL,
	target_type TEXT NOT NULL,
	endpoint TEXT NOT NULL,
	status TEXT NOT NULL,
	latency_ms REAL NOT NULL,
	summary TEXT NOT NULL,
	error TEXT NOT NULL,
	metrics_json TEXT NOT NULL,
	details_json TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_check_runs_target_ts ON check_runs(target_name, ts DESC);
CREATE INDEX IF NOT EXISTS idx_check_runs_ts ON check_runs(ts DESC);

CREATE TABLE IF NOT EXISTS alert_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	ts INTEGER NOT NULL,
	target_name TEXT NOT NULL,
	severity TEXT NOT NULL,
	rule TEXT NOT NULL,
	message TEXT NOT NULL,
	delivered INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_alert_events_ts ON alert_events(ts DESC);
`

// Open opens (or creates) a SQLite database at path and applies migrations.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	// Single writer connection keeps SQLite lock-free under concurrent pollers.
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init sqlite schema: %w", err)
	}

	return &Store{db: db}, nil
}

// Close closes the underlying SQLite database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// SaveResults inserts a batch of CheckResults inside a transaction.
func (s *Store) SaveResults(ctx context.Context, results []collector.CheckResult) error {
	if len(results) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO check_runs
			(ts, target_name, target_type, endpoint, status, latency_ms, summary, error, metrics_json, details_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("prepare insert check_runs: %w", err)
	}
	defer stmt.Close()

	for _, r := range results {
		metricsRaw, err := json.Marshal(r.Metrics)
		if err != nil {
			metricsRaw = []byte("{}")
		}
		detailsRaw, err := json.Marshal(r.Details)
		if err != nil {
			detailsRaw = []byte("{}")
		}
		if _, err := stmt.ExecContext(ctx,
			r.Timestamp.UTC().UnixMilli(),
			r.TargetName,
			r.TargetType,
			r.Endpoint,
			string(r.Status),
			r.LatencyMs,
			r.Summary,
			r.Error,
			string(metricsRaw),
			string(detailsRaw),
		); err != nil {
			return fmt.Errorf("insert check_run for %q: %w", r.TargetName, err)
		}
	}

	return tx.Commit()
}

// SaveAlert records a fired alert or recovery event.
func (s *Store) SaveAlert(ctx context.Context, evt AlertRecord) error {
	ts := evt.Timestamp
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	delivered := 0
	if evt.Delivered {
		delivered = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO alert_events (ts, target_name, severity, rule, message, delivered)
		VALUES (?, ?, ?, ?, ?, ?)
	`, ts.UTC().UnixMilli(), evt.TargetName, evt.Severity, evt.Rule, evt.Message, delivered)
	return err
}

// RecentChecks returns the most recent check logs (optionally filtered by targetName).
func (s *Store) RecentChecks(ctx context.Context, targetName string, limit int) ([]CheckLog, error) {
	if limit <= 0 {
		limit = 50
	}

	var rows *sql.Rows
	var err error
	if targetName != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, ts, target_name, target_type, endpoint, status, latency_ms, summary, error, metrics_json, details_json
			FROM check_runs
			WHERE target_name = ?
			ORDER BY ts DESC, id DESC
			LIMIT ?
		`, targetName, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, ts, target_name, target_type, endpoint, status, latency_ms, summary, error, metrics_json, details_json
			FROM check_runs
			ORDER BY ts DESC, id DESC
			LIMIT ?
		`, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("query check_runs: %w", err)
	}
	defer rows.Close()

	var logs []CheckLog
	for rows.Next() {
		var (
			rec         CheckLog
			tsMillis    int64
			statusStr   string
			metricsJSON string
			detailsJSON string
		)
		if err := rows.Scan(
			&rec.ID,
			&tsMillis,
			&rec.TargetName,
			&rec.TargetType,
			&rec.Endpoint,
			&statusStr,
			&rec.LatencyMs,
			&rec.Summary,
			&rec.Error,
			&metricsJSON,
			&detailsJSON,
		); err != nil {
			return nil, fmt.Errorf("scan check_run: %w", err)
		}
		rec.Timestamp = time.UnixMilli(tsMillis).UTC()
		rec.Status = collector.Status(statusStr)
		_ = json.Unmarshal([]byte(metricsJSON), &rec.Metrics)
		_ = json.Unmarshal([]byte(detailsJSON), &rec.Details)
		logs = append(logs, rec)
	}
	return logs, rows.Err()
}

// RecentAlerts returns the most recent alert events.
func (s *Store) RecentAlerts(ctx context.Context, limit int) ([]AlertRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, ts, target_name, severity, rule, message, delivered
		FROM alert_events
		ORDER BY ts DESC, id DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("query alert_events: %w", err)
	}
	defer rows.Close()

	var alerts []AlertRecord
	for rows.Next() {
		var (
			rec       AlertRecord
			tsMillis  int64
			delivered int
		)
		if err := rows.Scan(&rec.ID, &tsMillis, &rec.TargetName, &rec.Severity, &rec.Rule, &rec.Message, &delivered); err != nil {
			return nil, fmt.Errorf("scan alert_event: %w", err)
		}
		rec.Timestamp = time.UnixMilli(tsMillis).UTC()
		rec.Delivered = delivered == 1
		alerts = append(alerts, rec)
	}
	return alerts, rows.Err()
}

// TargetStats computes uptime and latency aggregations for a target since the given time.
func (s *Store) TargetStats(ctx context.Context, targetName string, since time.Time) (TargetSummary, error) {
	summary := TargetSummary{TargetName: targetName}
	row := s.db.QueryRowContext(ctx, `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status != 'down' THEN 1 ELSE 0 END), 0),
			COALESCE(AVG(latency_ms), 0),
			COALESCE(MAX(latency_ms), 0)
		FROM check_runs
		WHERE target_name = ? AND ts >= ?
	`, targetName, since.UTC().UnixMilli())

	if err := row.Scan(&summary.TotalChecks, &summary.UpChecks, &summary.AvgLatencyMs, &summary.MaxLatencyMs); err != nil {
		return summary, fmt.Errorf("query target stats: %w", err)
	}
	if summary.TotalChecks > 0 {
		summary.UptimePct = (float64(summary.UpChecks) / float64(summary.TotalChecks)) * 100.0
	}
	return summary, nil
}

// Prune deletes check runs and alert events older than retentionDays.
func (s *Store) Prune(ctx context.Context, retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).UnixMilli()
	res1, err := s.db.ExecContext(ctx, `DELETE FROM check_runs WHERE ts < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	n1, _ := res1.RowsAffected()

	res2, err := s.db.ExecContext(ctx, `DELETE FROM alert_events WHERE ts < ?`, cutoff)
	if err != nil {
		return n1, err
	}
	n2, _ := res2.RowsAffected()
	return n1 + n2, nil
}
