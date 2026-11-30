package wordlist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/helviojunior/shadowspray/pkg/spraydb"
)

func setup(t *testing.T) (*Manager, *spraydb.Store) {
	t.Helper()
	s, err := spraydb.Open(t.TempDir() + "/shadowspray.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	m, err := New(t.TempDir()+"/wordlists", s)
	if err != nil {
		t.Fatal(err)
	}
	return m, s
}

func TestCreateFromContentCountsLines(t *testing.T) {
	m, s := setup(t)
	w, err := m.CreateFromContent("users", "users", []byte("a\nb\n\n  \nc\n"))
	if err != nil {
		t.Fatal(err)
	}
	if w.Lines != 3 { // blank/whitespace lines ignored
		t.Fatalf("expected 3 lines, got %d", w.Lines)
	}
	if w.Source != spraydb.WordlistUpload || w.Filename == "" {
		t.Fatalf("wrong metadata: %+v", w)
	}
	// File persisted and listed.
	if _, err := os.Stat(m.Path(w)); err != nil {
		t.Fatalf("file not written: %v", err)
	}
	list, _ := s.ListWordlists()
	if len(list) != 1 || list[0].Name != "users" {
		t.Fatalf("list wrong: %+v", list)
	}
}

func TestCreateFromURLAndAudit(t *testing.T) {
	m, s := setup(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("pass1\npass2\npass3\n"))
	}))
	defer srv.Close()

	w, err := m.CreateFromURL(context.Background(), "common-pw", "passwords", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if w.Lines != 3 || w.Source != spraydb.WordlistURL || w.URL != srv.URL {
		t.Fatalf("url wordlist wrong: %+v", w)
	}
	// The download was audited.
	calls, _ := s.ListExternalCalls(spraydb.ExternalCallFilter{Provider: "wordlist"})
	if len(calls) != 1 || calls[0].StatusCode != 200 {
		t.Fatalf("download not audited: %+v", calls)
	}
}

func TestDeleteRemovesFileAndRow(t *testing.T) {
	m, s := setup(t)
	w, _ := m.CreateFromContent("x", "users", []byte("a\n"))
	if err := m.Delete(w.GUID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.Path(w)); !os.IsNotExist(err) {
		t.Fatal("file not deleted")
	}
	list, _ := s.ListWordlists()
	if len(list) != 0 {
		t.Fatalf("row not deleted: %+v", list)
	}
}
