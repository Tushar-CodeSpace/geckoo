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
