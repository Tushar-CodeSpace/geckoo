package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDefaultConfigPath(t *testing.T) {
	dir := t.TempDir()
	localPath := filepath.Join(dir, "local.yml")
	sysPath := filepath.Join(dir, "etc.yml")

	// Neither exists -> falls back to localPath (which triggers DefaultConfig upstream).
	if got := resolveDefaultConfigPath(localPath, sysPath); got != localPath {
		t.Fatalf("expected %q, got %q", localPath, got)
	}

	// Only /etc config exists -> resolves /etc path.
	if err := os.WriteFile(sysPath, []byte("host:\n  enabled: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveDefaultConfigPath(localPath, sysPath); got != sysPath {
		t.Fatalf("expected system config %q, got %q", sysPath, got)
	}

	// Local config overrides /etc config when present.
	if err := os.WriteFile(localPath, []byte("host:\n  enabled: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveDefaultConfigPath(localPath, sysPath); got != localPath {
		t.Fatalf("expected local override %q, got %q", localPath, got)
	}
}

func TestLoadRuntimeConfigDaemonPermissionFallback(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses 0000 file permissions")
	}

	dir := t.TempDir()
	secretCfg := filepath.Join(dir, "config.yml")
	if err := os.WriteFile(secretCfg, []byte("host:\n  enabled: true\n"), 0o000); err != nil {
		t.Fatal(err)
	}

	// Standalone without daemon should fail with permission denied.
	if _, _, err := loadRuntimeConfig(secretCfg, false, false, false); err == nil {
		t.Fatalf("expected permission error without daemon attached")
	}

	// Explicit --config or --validate should still fail with permission denied.
	if _, _, err := loadRuntimeConfig(secretCfg, true, false, true); err == nil {
		t.Fatalf("expected permission error when --config is explicitly set")
	}
	if _, _, err := loadRuntimeConfig(secretCfg, false, true, true); err == nil {
		t.Fatalf("expected permission error when --validate is set")
	}

	// Attaching to running daemon with default config discovery falls back to DefaultConfig.
	cfg, resolved, err := loadRuntimeConfig(secretCfg, false, false, true)
	if err != nil {
		t.Fatalf("expected daemon-attached fallback to succeed, got: %v", err)
	}
	if resolved != "" || cfg.Storage.IsEnabled() {
		t.Fatalf("expected DefaultConfig fallback (resolved=%q, storageEnabled=%v)", resolved, cfg.Storage.IsEnabled())
	}
}
