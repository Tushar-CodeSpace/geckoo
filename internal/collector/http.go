package collector

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/config"
)

const maxInspectBodyBytes = 1 << 20 // 1 MiB cap when inspecting body_contains

// CheckHTTP probes an HTTP/HTTPS endpoint and inspects TLS certificate metadata when applicable.
func CheckHTTP(ctx context.Context, target config.TargetConfig) CheckResult {
	cfg := target.HTTP
	res := newResult(target.Name, string(config.TargetHTTP), cfg.URL, target.Tags)
	timeout := time.Duration(target.TimeoutSeconds) * time.Second

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.InsecureSkipVerify,
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}

	req, err := http.NewRequestWithContext(ctx, cfg.Method, cfg.URL, nil)
	if err != nil {
		res.Status = StatusDown
		res.Error = fmt.Sprintf("build request: %v", err)
		res.Summary = res.Error
		return res
	}
	req.Header.Set("User-Agent", "geckoo-monitor/1.0")
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}

	start := time.Now()
	resp, err := client.Do(req)
	res.LatencyMs = elapsedMs(start)
	if err != nil {
		res.Status = StatusDown
		res.Error = fmt.Sprintf("http request failed: %v", err)
		res.Summary = res.Error
		return res
	}
	defer resp.Body.Close()

	res.Metrics["http_status"] = float64(resp.StatusCode)

	var tlsNote string
	if cfg.ShouldCheckTLS() && resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		cert := resp.TLS.PeerCertificates[0]
		daysLeft := time.Until(cert.NotAfter).Hours() / 24.0
		res.Metrics["tls_days_left"] = daysLeft
		res.Details["tls_expires_at"] = cert.NotAfter.UTC().Format(time.RFC3339)
		res.Details["tls_issuer"] = cert.Issuer.CommonName
		res.Details["tls_subject"] = cert.Subject.CommonName
		tlsNote = fmt.Sprintf(" | TLS %.0fd", daysLeft)
	}

	if !matchesExpectedStatus(resp.StatusCode, cfg) {
		res.Status = StatusDown
		res.Error = fmt.Sprintf("unexpected HTTP status %d", resp.StatusCode)
		res.Summary = fmt.Sprintf("HTTP %d (%.0fms)%s", resp.StatusCode, res.LatencyMs, tlsNote)
		return res
	}

	if cfg.BodyContains != "" {
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxInspectBodyBytes))
		if readErr != nil {
			res.Status = StatusDown
			res.Error = fmt.Sprintf("read body: %v", readErr)
			res.Summary = res.Error
			return res
		}
		if !strings.Contains(string(body), cfg.BodyContains) {
			res.Status = StatusDown
			res.Error = fmt.Sprintf("response body missing %q", cfg.BodyContains)
			res.Summary = fmt.Sprintf("HTTP %d body mismatch", resp.StatusCode)
			return res
		}
	}

	res.Summary = fmt.Sprintf("HTTP %d (%.0fms)%s", resp.StatusCode, res.LatencyMs, tlsNote)
	return res
}

func matchesExpectedStatus(code int, cfg *config.HTTPConfig) bool {
	if len(cfg.ExpectedStatuses) > 0 {
		return slices.Contains(cfg.ExpectedStatuses, code)
	}
	return code == cfg.ExpectedStatus
}
