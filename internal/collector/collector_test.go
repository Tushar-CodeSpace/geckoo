package collector

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Tushar-CodeSpace/geckoo/internal/config"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestCheckHTTPAndTLS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"healthy"}`))
	}))
	defer srv.Close()

	target := config.TargetConfig{
		Name:           "local-tls-api",
		Type:           config.TargetHTTP,
		TimeoutSeconds: 3,
		HTTP: &config.HTTPConfig{
			URL:                srv.URL,
			Method:             http.MethodGet,
			ExpectedStatus:     200,
			BodyContains:       `"healthy"`,
			InsecureSkipVerify: true,
		},
	}

	res := CheckHTTP(context.Background(), target)
	if res.Status != StatusUp {
		t.Fatalf("expected StatusUp, got %s (err=%s)", res.Status, res.Error)
	}
	if res.Metrics["http_status"] != 200 {
		t.Fatalf("expected http_status 200, got %v", res.Metrics["http_status"])
	}
	if _, ok := res.Metrics["tls_days_left"]; !ok {
		t.Fatalf("expected tls_days_left metric to be populated")
	}

	// Verify body mismatch marks target down.
	target.HTTP.BodyContains = "missing-token"
	badRes := CheckHTTP(context.Background(), target)
	if badRes.Status != StatusDown {
		t.Fatalf("expected StatusDown on body mismatch, got %s", badRes.Status)
	}
}

func TestCheckTCP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	target := config.TargetConfig{
		Name:           "local-tcp",
		Type:           config.TargetTCP,
		TimeoutSeconds: 2,
		TCP: &config.TCPConfig{
			Host: "127.0.0.1",
			Port: port,
		},
	}

	res := CheckTCP(context.Background(), target)
	if res.Status != StatusUp {
		t.Fatalf("expected StatusUp on open TCP port, got %s (%s)", res.Status, res.Error)
	}

	_ = ln.Close()
	downRes := CheckTCP(context.Background(), target)
	if downRes.Status != StatusDown {
		t.Fatalf("expected StatusDown after closing TCP listener, got %s", downRes.Status)
	}
}

func TestParseSSHProbeOutput(t *testing.T) {
	sample := `---LOAD---
0.75 0.62 0.51 2/310 9821
---MEM---
MemTotal:       16384000 kB
MemFree:         2048000 kB
MemAvailable:    8192000 kB
---DISK---
Filesystem     1024-blocks      Used Available Capacity Mounted on
/dev/sda1        100000000  42000000  58000000      42% /
---UPTIME---
86400.50 172000.00
---TEMP---
tz:acpitz:51000
hwmon:nvme:36850
hwmon:k10temp:53375
---UNAME---
Linux 6.8.0-45-generic x86_64
`
	cfg := &config.SSHConfig{DiskMount: "/"}
	m, err := parseSSHProbeOutput(sample, cfg)
	if err != nil {
		t.Fatalf("parseSSHProbeOutput failed: %v", err)
	}
	if m.Load1m != 0.75 {
		t.Fatalf("expected Load1m=0.75, got %v", m.Load1m)
	}
	if m.MemUsedPct != 50.0 {
		t.Fatalf("expected MemUsedPct=50.0, got %v", m.MemUsedPct)
	}
	if m.DiskUsedPct != 42.0 {
		t.Fatalf("expected DiskUsedPct=42.0, got %v", m.DiskUsedPct)
	}
	if m.UptimeSec != 86400.50 {
		t.Fatalf("expected UptimeSec=86400.5, got %v", m.UptimeSec)
	}
	if !m.HasTemp || m.TempC != 53.375 || m.TempSensor != "k10temp" {
		t.Fatalf("expected k10temp 53.375C, got HasTemp=%v TempC=%v Sensor=%q", m.HasTemp, m.TempC, m.TempSensor)
	}
	if m.OSInfo != "Linux 6.8.0-45-generic x86_64" {
		t.Fatalf("unexpected OSInfo: %q", m.OSInfo)
	}
}

func TestParseThermalReadings(t *testing.T) {
	if _, _, ok := parseThermalReadings(""); ok {
		t.Fatalf("expected empty thermal readings to return ok=false")
	}
	if _, _, ok := parseThermalReadings("tz:acpitz:0\nhwmon:bad:notanumber"); ok {
		t.Fatalf("expected invalid readings to return ok=false")
	}
	tempC, sensor, ok := parseThermalReadings("tz:acpitz:48000\nhwmon:coretemp:61500")
	if !ok || tempC != 61.5 || sensor != "coretemp" {
		t.Fatalf("expected coretemp 61.5C, got ok=%v temp=%v sensor=%q", ok, tempC, sensor)
	}
}

func TestParseSystemPingOutput(t *testing.T) {
	sample := `PING 1.1.1.1 (1.1.1.1) 56(84) bytes of data.
64 bytes from 1.1.1.1: icmp_seq=1 ttl=57 time=11.2 ms
64 bytes from 1.1.1.1: icmp_seq=2 ttl=57 time=13.4 ms

--- 1.1.1.1 ping statistics ---
2 packets transmitted, 2 received, 0% packet loss, time 1001ms
rtt min/avg/max/mdev = 11.200/12.300/13.400/1.100 ms`

	loss, avg, err := parseSystemPingOutput(sample)
	if err != nil {
		t.Fatalf("parseSystemPingOutput failed: %v", err)
	}
	if loss != 0 || avg != 12.3 {
		t.Fatalf("expected loss=0 avg=12.3, got loss=%v avg=%v", loss, avg)
	}
}

func TestPreferredHostKeyAlgorithms(t *testing.T) {
	edPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshEdPub, err := ssh.NewPublicKey(edPub)
	if err != nil {
		t.Fatal(err)
	}

	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	sshRSAPub, err := ssh.NewPublicKey(&rsaPriv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}

	khPath := filepath.Join(t.TempDir(), "known_hosts")
	content := knownhosts.Line([]string{"10.0.0.1"}, sshEdPub) + "\n" +
		knownhosts.Line([]string{"10.0.0.2"}, sshRSAPub) + "\n"
	if err := os.WriteFile(khPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cb, err := knownhosts.New(khPath)
	if err != nil {
		t.Fatal(err)
	}

	gotEd := preferredHostKeyAlgorithms(cb, "10.0.0.1:22", &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 22})
	if !reflect.DeepEqual(gotEd, []string{ssh.KeyAlgoED25519}) {
		t.Fatalf("expected [%s], got %v", ssh.KeyAlgoED25519, gotEd)
	}

	gotRSA := preferredHostKeyAlgorithms(cb, "10.0.0.2:22", &net.TCPAddr{IP: net.ParseIP("10.0.0.2"), Port: 22})
	wantRSA := []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}
	if !reflect.DeepEqual(gotRSA, wantRSA) {
		t.Fatalf("expected %v, got %v", wantRSA, gotRSA)
	}

	gotUnknown := preferredHostKeyAlgorithms(cb, "10.0.0.3:22", &net.TCPAddr{IP: net.ParseIP("10.0.0.3"), Port: 22})
	if len(gotUnknown) != 0 {
		t.Fatalf("expected empty algos for unknown host, got %v", gotUnknown)
	}
}

func TestSSHPoolReusesConnectionAndReconnectsOnDrop(t *testing.T) {
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}

	serverCfg := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) != "secret" {
				return nil, fmt.Errorf("bad password")
			}
			return nil, nil
		},
	}
	serverCfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var handshakes atomic.Int32
	var connsMu sync.Mutex
	var activeConns []*ssh.ServerConn

	go func() {
		for {
			tcpConn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				sConn, chans, reqs, err := ssh.NewServerConn(c, serverCfg)
				if err != nil {
					_ = c.Close()
					return
				}
				handshakes.Add(1)
				connsMu.Lock()
				activeConns = append(activeConns, sConn)
				connsMu.Unlock()

				go ssh.DiscardRequests(reqs)
				for newChan := range chans {
					if newChan.ChannelType() != "session" {
						_ = newChan.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					ch, chReqs, err := newChan.Accept()
					if err != nil {
						continue
					}
					go func(channel ssh.Channel, requests <-chan *ssh.Request) {
						defer channel.Close()
						for req := range requests {
							if req.Type == "exec" {
								if req.WantReply {
									_ = req.Reply(true, nil)
								}
								_, _ = channel.Write([]byte("---LOAD---\n0.25 0.20 0.15 1/100 1\n---MEM---\nMemTotal: 1000 kB\nMemAvailable: 500 kB\n---DISK---\nFilesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda1 100 25 75 25% /\n"))
								_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
								return
							}
							if req.WantReply {
								_ = req.Reply(false, nil)
							}
						}
					}(ch, chReqs)
				}
			}(tcpConn)
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	khPath := filepath.Join(t.TempDir(), "known_hosts")
	khLine := knownhosts.Line([]string{knownhosts.Normalize(ln.Addr().String())}, hostSigner.PublicKey())
	if err := os.WriteFile(khPath, []byte(khLine+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	target := config.TargetConfig{
		Name:           "mock-ssh",
		Type:           config.TargetSSH,
		TimeoutSeconds: 3,
		SSH: &config.SSHConfig{
			Host:           host,
			Port:           port,
			User:           "nido",
			Password:       "secret",
			KnownHostsPath: khPath,
			DiskMount:      "/",
		},
	}

	pool := NewSSHPool()
	defer pool.Close()

	// 1st check establishes the SSH connection.
	res1 := pool.Check(context.Background(), target)
	if res1.Status != StatusUp {
		t.Fatalf("first check failed: %s (%s)", res1.Status, res1.Error)
	}
	if handshakes.Load() != 1 {
		t.Fatalf("expected 1 handshake after first check, got %d", handshakes.Load())
	}

	// 2nd check reuses the existing SSH connection without re-authenticating.
	res2 := pool.Check(context.Background(), target)
	if res2.Status != StatusUp {
		t.Fatalf("second check failed: %s (%s)", res2.Status, res2.Error)
	}
	if handshakes.Load() != 1 {
		t.Fatalf("expected 1 handshake after second check (connection reuse), got %d", handshakes.Load())
	}

	// Drop the server-side connection and verify transparent reconnect on 3rd check.
	connsMu.Lock()
	for _, sc := range activeConns {
		_ = sc.Close()
	}
	connsMu.Unlock()

	res3 := pool.Check(context.Background(), target)
	if res3.Status != StatusUp {
		t.Fatalf("third check after drop failed: %s (%s)", res3.Status, res3.Error)
	}
	if handshakes.Load() != 2 {
		t.Fatalf("expected 2 handshakes after reconnect, got %d", handshakes.Load())
	}
}

func TestCheckSSHKeyboardInteractivePassword(t *testing.T) {
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}

	serverCfg := &ssh.ServerConfig{
		KeyboardInteractiveCallback: func(_ ssh.ConnMetadata, client ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			answers, err := client("nido", "", []string{"Password: "}, []bool{false})
			if err != nil || len(answers) != 1 || answers[0] != "secret-pass" {
				return nil, fmt.Errorf("bad keyboard-interactive password")
			}
			return nil, nil
		},
	}
	serverCfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			tcpConn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				sConn, chans, reqs, err := ssh.NewServerConn(c, serverCfg)
				if err != nil {
					_ = c.Close()
					return
				}
				defer sConn.Close()
				go ssh.DiscardRequests(reqs)
				for newChan := range chans {
					if newChan.ChannelType() != "session" {
						_ = newChan.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					ch, chReqs, err := newChan.Accept()
					if err != nil {
						continue
					}
					go func(channel ssh.Channel, requests <-chan *ssh.Request) {
						defer channel.Close()
						for req := range requests {
							if req.Type == "exec" {
								if req.WantReply {
									_ = req.Reply(true, nil)
								}
								_, _ = channel.Write([]byte("---LOAD---\n0.15 0.10 0.05 1/100 1\n---MEM---\nMemTotal: 1000 kB\nMemAvailable: 500 kB\n---DISK---\nFilesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda1 100 25 75 25% /\n"))
								_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
								return
							}
							if req.WantReply {
								_ = req.Reply(false, nil)
							}
						}
					}(ch, chReqs)
				}
			}(tcpConn)
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	target := config.TargetConfig{
		Name:           "kbd-ssh",
		Type:           config.TargetSSH,
		TimeoutSeconds: 3,
		SSH: &config.SSHConfig{
			Host:                  host,
			Port:                  port,
			User:                  "nido",
			Password:              "secret-pass",
			InsecureIgnoreHostKey: true,
			DiskMount:             "/",
		},
	}

	res := CheckSSH(context.Background(), target)
	if res.Status != StatusUp {
		t.Fatalf("expected StatusUp via keyboard-interactive password auth, got %s (%s)", res.Status, res.Error)
	}
}
