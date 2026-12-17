package collector

import "time"

// Status represents the health state of a monitored target or host.
type Status string

const (
	StatusUp   Status = "up"
	StatusWarn Status = "warn"
	StatusDown Status = "down"
)

// CheckResult is the unified telemetry and availability result for any check.
type CheckResult struct {
	Timestamp  time.Time          `json:"timestamp"`
	TargetName string             `json:"target_name"`
	TargetType string             `json:"target_type"`
	Endpoint   string             `json:"endpoint"`
	Status     Status             `json:"status"`
	LatencyMs  float64            `json:"latency_ms"`
	Summary    string             `json:"summary"`
	Error      string             `json:"error,omitempty"`
	Metrics    map[string]float64 `json:"metrics,omitempty"`
	Details    map[string]string  `json:"details,omitempty"`
	Tags       map[string]string  `json:"tags,omitempty"`
}

func newResult(name, targetType, endpoint string, tags map[string]string) CheckResult {
	return CheckResult{
		Timestamp:  time.Now().UTC(),
		TargetName: name,
		TargetType: targetType,
		Endpoint:   endpoint,
		Status:     StatusUp,
		Metrics:    make(map[string]float64),
		Details:    make(map[string]string),
		Tags:       tags,
	}
}
