package alert

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/collector"
	"github.com/Tushar-CodeSpace/geckoo/internal/config"
)

// Severity describes the urgency of an alert event.
type Severity string

const (
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
	SeverityRecovery Severity = "recovery"
)

// Event represents an alert or recovery triggered by a check result.
type Event struct {
	Timestamp  time.Time `json:"timestamp"`
	TargetName string    `json:"target_name"`
	TargetType string    `json:"target_type"`
	Endpoint   string    `json:"endpoint"`
	Severity   Severity  `json:"severity"`
	Rule       string    `json:"rule"`
	Message    string    `json:"message"`
	Delivered  bool      `json:"delivered"`
}

type ruleState struct {
	severity  Severity
	lastFired time.Time
}

// Engine evaluates check results against thresholds, tracks cooldowns, and dispatches alerts.
type Engine struct {
	cfg        config.Config
	thresholds map[string]config.ThresholdConfig
	dispatcher Dispatcher

	mu     sync.Mutex
	active map[string]ruleState
}

// Dispatcher sends alert events to an external destination.
type Dispatcher interface {
	Send(ctx context.Context, evt Event) error
}

// NewEngine creates an alert evaluation engine for the given config and optional dispatcher.
func NewEngine(cfg config.Config, dispatcher Dispatcher) *Engine {
	thresholds := make(map[string]config.ThresholdConfig)
	if cfg.Host.IsEnabled() {
		thresholds[cfg.Host.Name] = cfg.Host.Thresholds
	}
	for _, t := range cfg.Targets {
		if t.IsEnabled() {
			thresholds[t.Name] = t.Thresholds
		}
	}
	if dispatcher == nil {
		dispatcher = NewWebhookDispatcher(cfg.Alerts.Webhooks)
	}
	return &Engine{
		cfg:        cfg,
		thresholds: thresholds,
		dispatcher: dispatcher,
		active:     make(map[string]ruleState),
	}
}

// Evaluate checks all results against thresholds, updates result statuses on breaches,
// and dispatches deduplicated alert/recovery events.
func (e *Engine) Evaluate(ctx context.Context, results []collector.CheckResult) []Event {
	var fired []Event
	cooldown := time.Duration(e.cfg.Alerts.CooldownSeconds) * time.Second
	now := time.Now().UTC()

	for i := range results {
		res := &results[i]
		th := e.thresholds[res.TargetName]
		breaches := evaluateResult(*res, th)

		if len(breaches) > 0 && res.Status == collector.StatusUp {
			res.Status = collector.StatusWarn
		}

		// Collect active rule keys for this target to detect recoveries.
		currentRules := make(map[string]breach, len(breaches))
		for _, b := range breaches {
			currentRules[b.rule] = b
		}

		e.mu.Lock()
		// 1. Check recoveries for previously active rules on this target.
		prefix := res.TargetName + "::"
		for key := range e.active {
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			rule := strings.TrimPrefix(key, prefix)
			if _, stillBreached := currentRules[rule]; !stillBreached {
				delete(e.active, key)
				if e.cfg.Alerts.ShouldNotifyOnRecovery() {
					evt := Event{
						Timestamp:  now,
						TargetName: res.TargetName,
						TargetType: res.TargetType,
						Endpoint:   res.Endpoint,
						Severity:   SeverityRecovery,
						Rule:       rule,
						Message:    fmt.Sprintf("%s recovered (%s): %s", res.TargetName, rule, res.Summary),
					}
					fired = append(fired, evt)
				}
			}
		}

		// 2. Fire new or cooled-down breaches.
		for _, b := range breaches {
			key := prefix + b.rule
			prev, exists := e.active[key]
			escalated := exists && prev.severity == SeverityWarning && b.severity == SeverityCritical
			if !exists || escalated || now.Sub(prev.lastFired) >= cooldown {
				e.active[key] = ruleState{
					severity:  b.severity,
					lastFired: now,
				}
				fired = append(fired, Event{
					Timestamp:  now,
					TargetName: res.TargetName,
					TargetType: res.TargetType,
					Endpoint:   res.Endpoint,
					Severity:   b.severity,
					Rule:       b.rule,
					Message:    b.message,
				})
			}
		}
		e.mu.Unlock()
	}

	// Dispatch all triggered alerts outside the mutex.
	for i := range fired {
		if e.dispatcher != nil {
			if err := e.dispatcher.Send(ctx, fired[i]); err == nil {
				fired[i].Delivered = true
			}
		}
	}

	return fired
}

type breach struct {
	rule     string
	severity Severity
	message  string
}

func evaluateResult(res collector.CheckResult, th config.ThresholdConfig) []breach {
	if res.Status == collector.StatusDown {
		msg := res.Error
		if msg == "" {
			msg = res.Summary
		}
		return []breach{{
			rule:     "availability",
			severity: SeverityCritical,
			message:  fmt.Sprintf("%s (%s) is DOWN: %s", res.TargetName, res.Endpoint, msg),
		}}
	}

	var out []breach

	if load, ok := res.Metrics["load_1m"]; ok {
		if b, hit := checkHighMetric(res.TargetName, "cpu_load", load, th.CPULoadWarn, th.CPULoadCrit, ""); hit {
			out = append(out, b)
		}
	}
	if mem, ok := res.Metrics["mem_used_pct"]; ok {
		if b, hit := checkHighMetric(res.TargetName, "mem_used_pct", mem, th.MemPctWarn, th.MemPctCrit, "%"); hit {
			out = append(out, b)
		}
	}
	if disk, ok := res.Metrics["disk_used_pct"]; ok {
		if b, hit := checkHighMetric(res.TargetName, "disk_used_pct", disk, th.DiskPctWarn, th.DiskPctCrit, "%"); hit {
			out = append(out, b)
		}
	}
	if th.LatencyMsWarn > 0 || th.LatencyMsCrit > 0 {
		if b, hit := checkHighMetric(res.TargetName, "latency_ms", res.LatencyMs, th.LatencyMsWarn, th.LatencyMsCrit, "ms"); hit {
			out = append(out, b)
		}
	}
	if daysLeft, ok := res.Metrics["tls_days_left"]; ok {
		if th.TLSExpiryCritDays > 0 && daysLeft <= float64(th.TLSExpiryCritDays) {
			out = append(out, breach{
				rule:     "tls_expiry",
				severity: SeverityCritical,
				message:  fmt.Sprintf("%s TLS certificate expires in %.1f days (critical <= %dd)", res.TargetName, daysLeft, th.TLSExpiryCritDays),
			})
		} else if th.TLSExpiryWarnDays > 0 && daysLeft <= float64(th.TLSExpiryWarnDays) {
			out = append(out, breach{
				rule:     "tls_expiry",
				severity: SeverityWarning,
				message:  fmt.Sprintf("%s TLS certificate expires in %.1f days (warn <= %dd)", res.TargetName, daysLeft, th.TLSExpiryWarnDays),
			})
		}
	}
	if loss, ok := res.Metrics["packet_loss_pct"]; ok && loss > 0 && loss < 100 {
		out = append(out, breach{
			rule:     "packet_loss",
			severity: SeverityWarning,
			message:  fmt.Sprintf("%s experiencing %.0f%% packet loss", res.TargetName, loss),
		})
	}

	return out
}

func checkHighMetric(target, rule string, val, warn, crit float64, unit string) (breach, bool) {
	if crit > 0 && val >= crit {
		return breach{
			rule:     rule,
			severity: SeverityCritical,
			message:  fmt.Sprintf("%s %s is %.1f%s (critical >= %.1f%s)", target, rule, val, unit, crit, unit),
		}, true
	}
	if warn > 0 && val >= warn {
		return breach{
			rule:     rule,
			severity: SeverityWarning,
			message:  fmt.Sprintf("%s %s is %.1f%s (warn >= %.1f%s)", target, rule, val, unit, warn, unit),
		}, true
	}
	return breach{}, false
}
