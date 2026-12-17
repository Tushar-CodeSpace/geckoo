# geckoo

**geckoo** is an open-source, **fully agentless** system, service, and network monitor written in Go. Ship a single static binary—no agents, daemons, or sidecars installed on the hosts you monitor.

## Features

- **100% Agentless Collectors**
  - **SSH** — Polls remote Linux/Unix hosts over SSH (key or password auth, `known_hosts` verification) for CPU 1m load, memory usage, disk usage, uptime, and OS info via a single lightweight probe.
  - **HTTP / HTTPS + TLS** — Checks status codes, response body substring matches, latency, and TLS certificate expiration days / issuer.
  - **TCP** — Measures TCP port reachability and handshake latency.
  - **ICMP / Ping** — Native unprivileged/raw ICMP echo with automatic system `ping` fallback for packet loss and RTT.
  - **SNMP (v1 / v2c / v3)** — Polls routers, switches, firewalls, and NAS appliances (`sysName`, `sysUpTime`, `sysDescr`, plus custom OIDs).
  - **Local Host** — Direct `/proc` and `statfs` metrics for the controller machine.
- **Interactive Real-Time TUI & Headless Modes**
  - Built-in [`rtx`](https://github.com/Tushar-CodeSpace/rtx) React-style terminal dashboard with **continuous per-target real-time streaming** (`● LIVE`, `ONLINE`/`DEGRADED`/`OFFLINE` badges, live sparklines, resource gauges, 24h uptime %, and alert log).
  - `--once`, `--no-tui`, and `--json` flags for scripts, cron, Docker, and `systemd`.
- **SQLite Metric History & Check Logs**
  - Embedded pure-Go SQLite (`modernc.org/sqlite`, zero CGO) stores check runs, uptime statistics, and alert history with automatic retention pruning.
- **Threshold Alerting & Webhooks**
  - Per-target warning/critical thresholds (CPU load, RAM %, disk %, latency, TLS expiry days, packet loss).
  - Cooldown deduplication, escalation bypass, and recovery notifications delivered to **Generic Webhooks**, **Slack**, and **Discord**.

## Quick Install & Run

### Option 1: Debian / Ubuntu `apt` (Recommended — includes background `systemd` service)

Install `geckoo`, its `systemd` daemon (`geckoo.service`), and `/etc/geckoo/config.yml`:

```bash
curl -fsSL https://tushar-codespace.github.io/geckoo/install-apt.sh | sudo bash
```

Or add the APT repository manually:

```bash
curl -fsSL https://tushar-codespace.github.io/geckoo/geckoo-archive-keyring.gpg | sudo tee /usr/share/keyrings/geckoo-archive-keyring.gpg >/dev/null
echo "deb [signed-by=/usr/share/keyrings/geckoo-archive-keyring.gpg] https://tushar-codespace.github.io/geckoo stable main" | sudo tee /etc/apt/sources.list.d/geckoo.list
sudo apt update && sudo apt install -y geckoo
```

After installing via `apt`:
- **Config file**: `/etc/geckoo/config.yml` (preserved on upgrades; reload with `sudo systemctl reload geckoo`)
- **Database**: `/var/lib/geckoo/geckoo.db`
- **Background monitoring**: runs 24/7 via `geckoo.service` even when the TUI is closed (`sudo systemctl status geckoo`)
- **Attach TUI anytime**: simply run `geckoo` (automatically connects to the running daemon and displays `● DAEMON`)
- **Upgrade anytime**: `sudo apt update && sudo apt upgrade`

### Option 2: `go install`

```bash
go install github.com/Tushar-CodeSpace/geckoo/cmd/geckoo@latest
```

Run immediately with zero config (monitors local CPU, RAM, Disk, and CPU/system Temperature in real time):

```bash
geckoo
```

Or pass a config file (by default `geckoo` checks `./config.yml`, then `/etc/geckoo/config.yml`):

```bash
geckoo --config config.yml
```

### Option 3: One-Line Binary Installer Script

```bash
curl -fsSL https://raw.githubusercontent.com/Tushar-CodeSpace/geckoo/main/scripts/install.sh | bash
```

### Option 4: Build From Source

```bash
git clone https://github.com/Tushar-CodeSpace/geckoo.git
cd geckoo
cp config.example.yml config.yml
make install
geckoo --config config.yml
```

### Quick CLI Checks

```bash
# Validate configuration
geckoo --config config.yml --validate

# Run a single check cycle (table or JSON)
geckoo --config config.yml --once
geckoo --config config.yml --once --json
```

## CLI Flags

| Flag | Default | Description |
|---|---|---|
| `--config` | `config.yml` | Path to YAML configuration file |
| `--once` | `false` | Run one poll cycle, print results, and exit (exits `2` if any target is `DOWN`) |
| `--no-tui` | `false` | Run continuously in headless log mode (auto-enabled when stdout is not a TTY) |
| `--json` | `false` | Emit JSON output (`--once`, `--no-tui`, `--history`, `--alerts`) |
| `--history` | `false` | Display recent check logs from SQLite and exit |
| `--target` | `""` | Filter `--history` output to a specific target and show 24h uptime stats |
| `--alerts` | `false` | Display recent alert events from SQLite and exit |
| `--limit` | `30` | Maximum rows returned by `--history` / `--alerts` |
| `--validate` | `false` | Validate config syntax and target definitions, then exit |
| `--version` | `false` | Print version and commit hash |

## TUI Workspaces & Shortcuts

- `F1` / `F2` / `F3` / `F4` — Switch workspaces: **Overview**, **Fleet Matrix**, **Alert Center**, **Protocol Topology** (or click top tabs)
- `Ctrl+K` / `:` — Open fuzzy **Command Palette**
- `Tab` / `Shift+Tab` — Switch active pane (`[1] Monitored Targets`, `[2] Target Vitals`, `[3] Telemetry Stream`)
- `1` / `2` / `3` — Jump directly to pane 1, 2, or 3 (or click any pane)
- `↑` / `↓`, `j` / `k`, `PgUp` / `PgDn` — Navigate targets or scroll telemetry stream / alert log
- `/` — Live filter targets and telemetry stream (`Enter` to apply, `Esc` to clear)
- `s` — Cycle target sort order (`Default`, `Severity`, `Latency`, `Name`, `Uptime`)
- `e` — Toggle Issues-Only view (`DEGRADED` / `OFFLINE` hosts)
- `Enter` / `i` — Pin / unpin Telemetry Stream or open Deep Target Inspector modal
- `g` / `v` — Burst probe 5x on selected host / Toggle threshold overlay in Vitals
- `t` / `w` / `a` — Switch Telemetry Stream between `LOG`, `JSON`, `HEX` packet sniffer, and `ALERTS`
- `p` / `r` / `x` — Pause-resume polling / Immediate poll refresh / Export JSON fleet snapshot
- `c` — Cycle NOC color theme (`PitchGreen` / `TokyoNight` / `AmberOps` / `NordFrost`)
- `?` — Toggle keybinding help panel
- `q` / `Ctrl+C` — Quit

## Configuration

See [`config.example.yml`](config.example.yml) for a full example covering SSH, HTTP/TLS, TCP, ICMP, SNMPv2c/v3, thresholds, SQLite retention, and Slack/Discord/Generic webhooks.

Environment variables like `${SNMP_COMMUNITY}` or `${SLACK_WEBHOOK_URL}` are expanded automatically at load time so secrets stay out of YAML files.

## Deployment

### Docker

```bash
make docker
docker run --rm -v "$PWD/config.yml:/etc/geckoo/config.yml:ro" -v geckoo-data:/data geckoo:0.1.0
```

### systemd

1. Build and install the binary to `/usr/local/bin/geckoo`.
2. Copy `config.yml` to `/etc/geckoo/config.yml`.
3. Create system user `geckoo` and state directory `/var/lib/geckoo`.
4. Install [`deploy/geckoo.service`](deploy/geckoo.service) to `/etc/systemd/system/geckoo.service`, then run:
   ```bash
   sudo systemctl daemon-reload
   sudo systemctl enable --now geckoo
   ```

### Cross-Platform Releases

```bash
./scripts/build-release.sh
```

Produces static tarballs and `checksums.txt` in `dist/` for `linux/amd64`, `linux/arm64`, `darwin/amd64`, and `darwin/arm64`.

## License

[MIT](LICENSE)
