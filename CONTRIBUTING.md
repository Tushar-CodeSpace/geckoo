# Contributing to geckoo

Thank you for helping improve `geckoo`!

## Development Setup

- Go 1.27+ (pure Go, `CGO_ENABLED=0` compatible)
- Run tests:
  ```bash
  make test
  ```
- Run static checks:
  ```bash
  make vet
  ```
- Build & validate config:
  ```bash
  make build
  ./geckoo --config config.yml --validate
  ./geckoo --config config.yml --once
  ```

## Project Layout

- `cmd/geckoo/` — CLI entrypoint, flags, `/etc/geckoo/config.yml` lookup, daemon & headless loops
- `internal/config/` — YAML schema, `${ENV_VAR}` expansion, defaults, validation
- `internal/collector/` — Agentless checks (`host`, `ssh`, `http`, `tcp`, `icmp`, `snmp`, `runner`)
- `internal/daemon/` — Always-on background service, SIGHUP reload, Unix socket IPC for TUI attach
- `internal/storage/` — Pure-Go SQLite (`WAL`) persistence, uptime aggregations, retention pruning
- `internal/alert/` — Threshold evaluation, cooldown deduplication, recovery notifications, webhooks
- `internal/tui/` — Interactive [`rtx`](https://github.com/Tushar-CodeSpace/rtx) real-time terminal dashboard
- `packaging/` & `scripts/` — `systemd` unit, `.deb` packaging, and signed APT repository tooling

## Pull Request Guidelines

1. Keep `geckoo` **fully agentless** and **CGO-free** (`CGO_ENABLED=0` must pass).
2. Add unit tests for new collectors, daemon APIs, config options, or alerting rules without relying on external internet hosts.
3. Never commit secrets, credentials, `.db` files, or private keys (`${ENV_VAR}` only).
4. Run `go test -race ./...` and `go vet ./...` before submitting.
5. Fork the repository, create a feature branch, and open a Pull Request against `main` (all PRs require CI checks and maintainer review).
6. For security vulnerabilities, follow [SECURITY.md](SECURITY.md) rather than opening a public issue or PR.
