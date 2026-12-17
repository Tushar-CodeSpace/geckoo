package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/config"
)

// WebhookDispatcher delivers alert events to HTTP webhooks (generic, Slack, Discord).
type WebhookDispatcher struct {
	webhooks []config.WebhookConfig
	client   *http.Client
}

// NewWebhookDispatcher creates a dispatcher for the configured webhook destinations.
func NewWebhookDispatcher(webhooks []config.WebhookConfig) *WebhookDispatcher {
	return &WebhookDispatcher{
		webhooks: webhooks,
		client:   &http.Client{Timeout: 8 * time.Second},
	}
}

// Send delivers evt to all matching webhooks.
func (d *WebhookDispatcher) Send(ctx context.Context, evt Event) error {
	if len(d.webhooks) == 0 {
		return nil
	}

	var firstErr error
	for _, wh := range d.webhooks {
		if !severityMatches(evt.Severity, wh.MinSeverity) {
			continue
		}
		payload, err := marshalPayload(wh.Type, evt)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, wh.URL, bytes.NewReader(payload))
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "geckoo-alerts/1.0")
		for k, v := range wh.Headers {
			req.Header.Set(k, v)
		}

		resp, err := d.client.Do(req)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			if firstErr == nil {
				firstErr = fmt.Errorf("webhook %q returned HTTP %d", wh.Name, resp.StatusCode)
			}
		}
	}
	return firstErr
}

func severityMatches(evtSev Severity, minSev string) bool {
	if evtSev == SeverityRecovery || evtSev == SeverityCritical {
		return true
	}
	return strings.ToLower(minSev) != "critical"
}

func marshalPayload(whType string, evt Event) ([]byte, error) {
	switch strings.ToLower(whType) {
	case "slack":
		emoji := ":warning:"
		color := "#f59e0b"
		switch evt.Severity {
		case SeverityCritical:
			emoji = ":rotating_light:"
			color = "#ef4444"
		case SeverityRecovery:
			emoji = ":white_check_mark:"
			color = "#22c55e"
		}
		return json.Marshal(map[string]any{
			"text": fmt.Sprintf("%s *[%s]* %s", emoji, strings.ToUpper(string(evt.Severity)), evt.Message),
			"attachments": []map[string]any{
				{
					"color": color,
					"fields": []map[string]any{
						{"title": "Target", "value": evt.TargetName, "short": true},
						{"title": "Rule", "value": evt.Rule, "short": true},
						{"title": "Endpoint", "value": evt.Endpoint, "short": true},
						{"title": "Type", "value": evt.TargetType, "short": true},
					},
					"ts": evt.Timestamp.Unix(),
				},
			},
		})
	case "discord":
		color := 0xf59e0b
		switch evt.Severity {
		case SeverityCritical:
			color = 0xef4444
		case SeverityRecovery:
			color = 0x22c55e
		}
		return json.Marshal(map[string]any{
			"embeds": []map[string]any{
				{
					"title":       fmt.Sprintf("[%s] %s — %s", strings.ToUpper(string(evt.Severity)), evt.TargetName, evt.Rule),
					"description": evt.Message,
					"color":       color,
					"timestamp":   evt.Timestamp.Format(time.RFC3339),
					"fields": []map[string]any{
						{"name": "Type", "value": evt.TargetType, "inline": true},
						{"name": "Endpoint", "value": evt.Endpoint, "inline": true},
					},
				},
			},
		})
	default:
		return json.Marshal(evt)
	}
}
