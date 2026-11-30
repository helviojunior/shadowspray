package dockerx

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveLocalHostFromContext(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("DOCKER_CONTEXT", "")

	// ~/.docker/config.json -> currentContext = "kiri"
	cfgDir := filepath.Join(home, ".docker")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(`{"currentContext":"kiri"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// ~/.docker/contexts/meta/<sha256(kiri)>/meta.json
	sum := sha256.Sum256([]byte("kiri"))
	metaDir := filepath.Join(cfgDir, "contexts", "meta", hex.EncodeToString(sum[:]))
	if err := os.MkdirAll(metaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := "unix:///Users/x/.kiri/run/docker.sock"
	meta := `{"Endpoints":{"docker":{"Host":"` + want + `"}},"Name":"kiri"}`
	if err := os.WriteFile(filepath.Join(metaDir, "meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := resolveLocalHost(); got != want {
		t.Fatalf("resolveLocalHost() = %q, want %q", got, want)
	}
}

func TestResolveLocalHostPrefersEnv(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://1.2.3.4:2375")
	if got := resolveLocalHost(); got != "tcp://1.2.3.4:2375" {
		t.Fatalf("env not honored: %q", got)
	}
}
