# Security Policy

## Supported Versions

Security updates are applied to the latest release series and distributed via both GitHub Releases and the signed APT repository (`apt update && apt upgrade`).

| Version | Supported |
| ------- | --------- |
| 0.2.x   | Yes       |
| < 0.2   | Upgrade to latest |

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues or pull requests.**

If you discover a security issue in `geckoo` (such as privilege escalation in the systemd service or Unix socket IPC, command injection in SSH probes, or credential leaks), please report it privately using GitHub Security Advisories:

- Open a private report at: **https://github.com/Tushar-CodeSpace/geckoo/security/advisories/new**

Please include:
1. A clear description of the vulnerability and potential impact.
2. Steps or a minimal proof of concept to reproduce the issue.
3. Affected version(s), OS/distribution, and configuration details (with secrets redacted).

You can expect an acknowledgment within **72 hours** and coordinated disclosure once a fix and new release/APT package are published.

## Hardening Notes for Operators

- Keep `/etc/geckoo/config.yml` free of hardcoded secrets—use `${ENV_VAR}` expansion or systemd `EnvironmentFile=`.
- Verify APT packages with the official archive signing key (`packaging/apt/geckoo-archive-keyring.gpg`).
- Never set `insecure_ignore_host_key: true` on SSH targets in production; provide `known_hosts_path`.
