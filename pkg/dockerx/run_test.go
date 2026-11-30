package dockerx

import (
	"archive/tar"
	"bytes"
	"io"
	"testing"
)

func TestTarFilesStripsLeadingSlash(t *testing.T) {
	r, err := tarFiles(map[string][]byte{
		"/u01/spray_000001.txt": []byte("a@acme.com:P1\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(r)
	hdr, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if hdr.Name != "u01/spray_000001.txt" {
		t.Fatalf("entry name not rooted at /: %q", hdr.Name)
	}
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, tr); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "a@acme.com:P1\n" {
		t.Fatalf("content wrong: %q", buf.String())
	}
}
