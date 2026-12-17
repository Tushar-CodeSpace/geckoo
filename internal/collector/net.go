package collector

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Tushar-CodeSpace/geckoo/internal/config"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// CheckTCP verifies TCP port reachability and measures handshake latency.
func CheckTCP(ctx context.Context, target config.TargetConfig) CheckResult {
	cfg := target.TCP
	endpoint := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	res := newResult(target.Name, string(config.TargetTCP), endpoint, target.Tags)
	timeout := time.Duration(target.TimeoutSeconds) * time.Second

	dialer := net.Dialer{Timeout: timeout}
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", endpoint)
	res.LatencyMs = elapsedMs(start)
	if err != nil {
		res.Status = StatusDown
		res.Error = fmt.Sprintf("tcp dial failed: %v", err)
		res.Summary = res.Error
		return res
	}
	_ = conn.Close()

	res.Summary = fmt.Sprintf("TCP open (%.1fms)", res.LatencyMs)
	return res
}

// CheckICMP performs ICMP echo requests, falling back to system ping if raw/unprivileged ICMP sockets are restricted.
func CheckICMP(ctx context.Context, target config.TargetConfig) CheckResult {
	cfg := target.ICMP
	res := newResult(target.Name, string(config.TargetICMP), cfg.Host, target.Tags)
	timeout := time.Duration(target.TimeoutSeconds) * time.Second

	lossPct, avgMs, err := pingNative(ctx, cfg.Host, cfg.Count, timeout)
	if err != nil && isPermissionErr(err) {
		lossPct, avgMs, err = pingSystem(ctx, cfg.Host, cfg.Count, target.TimeoutSeconds)
	}

	if err != nil {
		res.Status = StatusDown
		res.Error = err.Error()
		res.Summary = err.Error()
		return res
	}

	res.LatencyMs = avgMs
	res.Metrics["packet_loss_pct"] = lossPct
	if lossPct >= 100 {
		res.Status = StatusDown
		res.Error = "100% packet loss"
		res.Summary = "100% packet loss"
		return res
	}
	if lossPct > 0 {
		res.Status = StatusWarn
	}

	res.Summary = fmt.Sprintf("RTT %.1fms | loss %.0f%%", avgMs, lossPct)
	return res
}

func pingNative(ctx context.Context, host string, count int, timeout time.Duration) (float64, float64, error) {
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return 100, 0, fmt.Errorf("resolve %q: %w", host, err)
	}

	targetIP := ips[0].IP
	isV6 := targetIP.To4() == nil

	var conn *icmp.PacketConn
	var dst net.Addr
	var proto int
	var echoType icmp.Type

	if isV6 {
		conn, err = icmp.ListenPacket("udp6", "::")
		if err != nil {
			conn, err = icmp.ListenPacket("ip6:ipv6-icmp", "::")
		}
		if err != nil {
			return 100, 0, err
		}
		proto = 58 // ICMPv6
		echoType = ipv6.ICMPTypeEchoRequest
		if _, isUDP := conn.LocalAddr().(*net.UDPAddr); isUDP {
			dst = &net.UDPAddr{IP: targetIP}
		} else {
			dst = &net.IPAddr{IP: targetIP}
		}
	} else {
		conn, err = icmp.ListenPacket("udp4", "0.0.0.0")
		if err != nil {
			conn, err = icmp.ListenPacket("ip4:icmp", "0.0.0.0")
		}
		if err != nil {
			return 100, 0, err
		}
		proto = 1 // ICMPv4
		echoType = ipv4.ICMPTypeEcho
		if _, isUDP := conn.LocalAddr().(*net.UDPAddr); isUDP {
			dst = &net.UDPAddr{IP: targetIP}
		} else {
			dst = &net.IPAddr{IP: targetIP}
		}
	}
	defer conn.Close()

	id := os.Getpid() & 0xffff
	received := 0
	var totalRTT time.Duration

	for seq := 1; seq <= count; seq++ {
		select {
		case <-ctx.Done():
			return 100, 0, ctx.Err()
		default:
		}

		msg := icmp.Message{
			Type: echoType,
			Code: 0,
			Body: &icmp.Echo{
				ID:   id,
				Seq:  seq,
				Data: []byte("geckoo-ping"),
			},
		}
		wb, err := msg.Marshal(nil)
		if err != nil {
			return 100, 0, fmt.Errorf("marshal icmp: %w", err)
		}

		start := time.Now()
		if err := conn.SetDeadline(start.Add(timeout)); err != nil {
			return 100, 0, err
		}
		if _, err := conn.WriteTo(wb, dst); err != nil {
			continue
		}

		rb := make([]byte, 1500)
		for {
			n, _, err := conn.ReadFrom(rb)
			if err != nil {
				break
			}
			rm, err := icmp.ParseMessage(proto, rb[:n])
			if err != nil {
				continue
			}
			if (!isV6 && rm.Type == ipv4.ICMPTypeEchoReply) || (isV6 && rm.Type == ipv6.ICMPTypeEchoReply) {
				if echo, ok := rm.Body.(*icmp.Echo); ok && echo.Seq == seq {
					received++
					totalRTT += time.Since(start)
					break
				}
			}
		}
	}

	lossPct := (float64(count-received) / float64(count)) * 100
	var avgMs float64
	if received > 0 {
		avgMs = float64(totalRTT.Microseconds()) / 1000.0 / float64(received)
	}
	return lossPct, avgMs, nil
}

func isPermissionErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "permission denied") || strings.Contains(s, "operation not permitted")
}

func pingSystem(ctx context.Context, host string, count, timeoutSec int) (float64, float64, error) {
	if timeoutSec <= 0 {
		timeoutSec = 2
	}
	cmd := exec.CommandContext(ctx, "ping", "-n", "-c", strconv.Itoa(count), "-W", strconv.Itoa(timeoutSec), host)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()

	loss, avg, parseErr := parseSystemPingOutput(out.String())
	if parseErr == nil {
		return loss, avg, nil
	}
	if err != nil {
		return 100, 0, fmt.Errorf("ping failed: %v", err)
	}
	return 100, 0, parseErr
}

var (
	pingLossRe = regexp.MustCompile(`(\d+(?:\.\d+)?)%\s+packet loss`)
	pingRTTRe  = regexp.MustCompile(`(?:rtt|round-trip)\s+min/avg/max(?:/[a-z]+)?\s*=\s*[\d.]+/([\d.]+)/`)
)

func parseSystemPingOutput(raw string) (lossPct float64, avgMs float64, err error) {
	lossMatch := pingLossRe.FindStringSubmatch(raw)
	if len(lossMatch) < 2 {
		return 100, 0, fmt.Errorf("unable to parse ping output")
	}
	lossPct, err = strconv.ParseFloat(lossMatch[1], 64)
	if err != nil {
		return 100, 0, err
	}
	if rttMatch := pingRTTRe.FindStringSubmatch(raw); len(rttMatch) >= 2 {
		avgMs, _ = strconv.ParseFloat(rttMatch[1], 64)
	}
	return lossPct, avgMs, nil
}
