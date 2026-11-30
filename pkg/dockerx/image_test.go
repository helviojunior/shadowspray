package dockerx

import (
	"archive/tar"
	"io"
	"testing"

	dockerassets "github.com/helviojunior/shadowspray/docker"
)

func TestTarFromEmbeddedContext(t *testing.T) {
	r, err := TarFromFS(dockerassets.TrevorSpray, dockerassets.TrevorSprayRoot)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(r)
	names := map[string]int64{} // name -> mode
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names[h.Name] = h.Mode
		if _, err := io.Copy(io.Discard, tr); err != nil {
			t.Fatal(err)
		}
	}
	// Dockerfile must be at the context root (no "trevorspray/" prefix).
	if _, ok := names["Dockerfile"]; !ok {
		t.Fatalf("Dockerfile not at context root; entries: %v", names)
	}
	// Scripts are executable.
	if m, ok := names["run.sh"]; !ok || m != 0o755 {
		t.Fatalf("run.sh missing or not executable (mode %o)", m)
	}
	if _, ok := names["audit_shim.py"]; !ok {
		t.Fatal("audit_shim.py missing from context")
	}
}
