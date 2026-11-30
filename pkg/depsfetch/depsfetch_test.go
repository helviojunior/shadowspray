package depsfetch

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCandidatesOrder(t *testing.T) {
	// A release version yields tag-first, then main.
	c := candidates("1.2.3")
	if len(c) != 2 || c[0].ref != "v1.2.3" || c[1].ref != "main" {
		t.Fatalf("release candidates wrong: %+v", c)
	}
	// "dev" (non-release) goes straight to main.
	c = candidates("dev")
	if len(c) != 1 || c[0].ref != "main" {
		t.Fatalf("dev candidates wrong: %+v", c)
	}
}

func makeZip(t *testing.T, top string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(top + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFetchAndExtract(t *testing.T) {
	zipBytes := makeZip(t, "shadowspray-main", map[string]string{
		"docker/trevorspray/Dockerfile":    "FROM python:3.11-slim\n",
		"docker/trevorspray/run.sh":        "#!/bin/bash\n",
		"docker/trevorspray/audit_shim.py": "# shim\n",
		"README.md":                        "hi",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "main")
	if err := fetchAndExtract(srv.URL, dest); err != nil {
		t.Fatalf("fetchAndExtract: %v", err)
	}
	// The top folder is stripped: docker/... is directly under dest.
	if !fileExists(filepath.Join(dest, ContextRoot, "Dockerfile")) {
		t.Fatalf("Dockerfile not extracted to %s", filepath.Join(dest, ContextRoot))
	}
	if !fileExists(filepath.Join(dest, ContextRoot, "run.sh")) {
		t.Fatal("run.sh missing")
	}
	// A temp dir must not be left behind.
	if _, err := os.Stat(dest + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp dir not cleaned up")
	}
}

func TestFetchAndExtractRejectsBadStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
	}))
	defer srv.Close()
	if err := fetchAndExtract(srv.URL, filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("expected error on 404")
	}
}
