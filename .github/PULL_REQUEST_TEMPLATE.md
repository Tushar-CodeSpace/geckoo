## Summary

<!-- Describe what this PR changes and why. -->

## Type of Change

- [ ] Bug fix
- [ ] New feature / collector / visualization
- [ ] Security hardening / dependency update
- [ ] Documentation / packaging

## Verification Checklist

- [ ] `go vet ./...` passes
- [ ] `go test -race -v ./...` passes without skipping tests
- [ ] `CGO_ENABLED=0 go build ./cmd/geckoo` succeeds
- [ ] No secrets, tokens, private keys, or personal host IPs included
- [ ] Updated tests and documentation where applicable
