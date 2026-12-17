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

- `cmd/geckoo/` — CLI entrypoint, flags, headless loop, history/alerts viewers
- `internal/config/` — YAML schema, `${ENV_VAR}` expansion, defaults, validation
- `internal/collector/` — Agentless checks (`host`, `ssh`, `http`, `tcp`, `icmp`, `snmp`, `runner`)
- `internal/storage/` — Pure-Go SQLite persistence, uptime aggregations, retention pruning
- `internal/alert/` — Threshold evaluation, cooldown deduplication, recovery notifications, webhooks
- `internal/tui/` — Interactive Bubbletea live terminal dashboard

## Pull Request Guidelines

1. Keep `geckoo` **fully agentless** and **CGO-free** (`CGO_ENABLED=0` must pass).
2. Add unit tests for new collectors, config options, or alerting rules without relying on external internet hosts.
3. Never commit secrets or credentials in example configs.
4. Run `go test -race ./...` and `go vet ./...` before submitting.
