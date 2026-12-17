package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/storage"
)

// Client attaches to a running geckoo background daemon over its Unix domain socket.
type Client struct {
	sockPath string
	httpCli  *http.Client
	stream   *http.Client
}

// Connect checks whether a healthy geckoo daemon is listening on sockPath.
func Connect(ctx context.Context, sockPath string) (*Client, error) {
	if sockPath == "" {
		sockPath = ResolveSocketPath()
	}

	dialer := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sockPath)
	}

	c := &Client{
		sockPath: sockPath,
		httpCli: &http.Client{
			Transport: &http.Transport{DialContext: dialer},
			Timeout:   5 * time.Second,
		},
		stream: &http.Client{
			Transport: &http.Transport{DialContext: dialer},
		},
	}

	probeCtx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, "http://geckoo/api/health", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return nil, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("daemon health returned %s", resp.Status)
	}
	return c, nil
}

// SocketPath returns the connected Unix socket path.
func (c *Client) SocketPath() string {
	if c == nil {
		return ""
	}
	return c.sockPath
}

// Snapshot fetches the daemon's current fleet state, history, uptimes, and alerts.
func (c *Client) Snapshot(ctx context.Context) (Snapshot, error) {
	var snap Snapshot
	err := c.getJSON(ctx, "/api/snapshot", &snap)
	return snap, err
}

// History fetches stored check logs from the running daemon.
func (c *Client) History(ctx context.Context, target string, limit int) ([]storage.CheckLog, error) {
	q := url.Values{}
	if target != "" {
		q.Set("target", target)
	}
	if limit > 0 {
		q.Set("limit", fmt.Sprintf("%d", limit))
	}
	var out []storage.CheckLog
	err := c.getJSON(ctx, "/api/history?"+q.Encode(), &out)
	return out, err
}

// Alerts fetches stored alert records from the running daemon.
func (c *Client) Alerts(ctx context.Context, limit int) ([]storage.AlertRecord, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", fmt.Sprintf("%d", limit))
	}
	var out []storage.AlertRecord
	err := c.getJSON(ctx, "/api/alerts?"+q.Encode(), &out)
	return out, err
}

// Burst triggers a 5x burst probe for target in the daemon.
func (c *Client) Burst(ctx context.Context, target string) error {
	q := url.Values{}
	q.Set("target", target)
	return c.postEmpty(ctx, "/api/burst?"+q.Encode())
}

// Sync triggers an immediate full fleet check in the daemon.
func (c *Client) Sync(ctx context.Context) error {
	return c.postEmpty(ctx, "/api/sync")
}

// Subscribe streams real-time telemetry events until ctx is cancelled,
// automatically reconnecting if the daemon briefly restarts (e.g. during apt upgrade).
func (c *Client) Subscribe(ctx context.Context, onEvent func(StreamEvent)) {
	for {
		if ctx.Err() != nil {
			return
		}
		_ = c.streamOnce(ctx, onEvent)
		select {
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
			return
		}
	}
}

func (c *Client) streamOnce(ctx context.Context, onEvent func(StreamEvent)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://geckoo/api/stream", nil)
	if err != nil {
		return err
	}
	resp, err := c.stream.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("stream status %s", resp.Status)
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var evt StreamEvent
		if err := json.Unmarshal(line, &evt); err == nil && onEvent != nil {
			onEvent(evt)
		}
	}
	return sc.Err()
}

func (c *Client) getJSON(ctx context.Context, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://geckoo"+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GET %s returned %s", path, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func (c *Client) postEmpty(ctx context.Context, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://geckoo"+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("POST %s returned %s", path, resp.Status)
	}
	return nil
}
