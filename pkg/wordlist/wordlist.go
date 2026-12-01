// Package wordlist manages named wordlists (users/passwords): uploaded content
// or a downloaded URL, stored as files under the data directory (current dir or
// HOME, per config), with the line count recorded in the database.
package wordlist

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
)

const maxBytes = 256 << 20 // 256 MiB per wordlist

// Manager stores wordlist files under dir and their metadata in the store.
type Manager struct {
	dir    string
	store  *spraydb.Store
	client *http.Client
}

// New creates the manager and ensures the wordlists directory exists.
func New(dir string, store *spraydb.Store) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Manager{dir: dir, store: store, client: &http.Client{Timeout: 120 * time.Second}}, nil
}

// Path is the on-disk path of a wordlist file.
func (m *Manager) Path(w *spraydb.Wordlist) string {
	return filepath.Join(m.dir, w.Filename)
}

// countLines counts non-empty lines (the usable entry count) and the byte size.
func countLines(b []byte) int {
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

// CreateFromContent saves uploaded content as a wordlist of the given kind.
func (m *Manager) CreateFromContent(name, kind string, content []byte) (*spraydb.Wordlist, error) {
	return m.save(name, kind, spraydb.WordlistUpload, "", content)
}

// CreateFromURL downloads a URL and saves it as a wordlist of the given kind.
// The download is recorded in the external_calls audit trail.
func (m *Manager) CreateFromURL(ctx context.Context, name, kind, url string) (*spraydb.Wordlist, error) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("url must be http(s)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "shadowspray")
	start := time.Now()
	resp, err := m.client.Do(req)
	dur := int(time.Since(start).Milliseconds())
	status := 0
	var content []byte
	if err == nil {
		status = resp.StatusCode
		content, _ = io.ReadAll(io.LimitReader(resp.Body, maxBytes))
		resp.Body.Close()
	}
	// Audit the outbound fetch (never fatal).
	if m.store != nil {
		_, _ = m.store.InsertExternalCall(&spraydb.ExternalCall{
			InstanceID: "backend", Provider: "wordlist", Context: name, Method: "GET",
			URL: url, StatusCode: status, DurationMS: dur,
			SrcRowID: fmt.Sprintf("wl-%d", time.Now().UnixNano()),
			Error:    errStr(err),
		})
	}
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("download failed: status %d", status)
	}
	return m.save(name, kind, spraydb.WordlistURL, url, content)
}

func (m *Manager) save(name, kind, source, url string, content []byte) (*spraydb.Wordlist, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("name is required")
	}
	w := &spraydb.Wordlist{Name: name, Kind: kind, Source: source, URL: url}
	w.GUID = uuid.NewString()
	w.Filename = w.GUID + ".txt"
	w.Lines = countLines(content)
	w.Size = int64(len(content))

	if err := os.WriteFile(m.Path(w), content, 0o600); err != nil {
		return nil, err
	}
	if err := m.store.CreateWordlist(w); err != nil {
		_ = os.Remove(m.Path(w))
		return nil, err
	}
	return w, nil
}

// UpdateContent rewrites a wordlist's file with new content (inline editor),
// recomputes its line count/size and flips the source to "inline". Returns the
// refreshed wordlist metadata.
func (m *Manager) UpdateContent(guid string, content []byte) (*spraydb.Wordlist, error) {
	w, err := m.store.GetWordlistByGUID(guid)
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > maxBytes {
		return nil, fmt.Errorf("content too large")
	}
	if err := os.WriteFile(m.Path(w), content, 0o600); err != nil {
		return nil, err
	}
	w.Lines = countLines(content)
	w.Size = int64(len(content))
	w.Source = spraydb.WordlistInline
	if err := m.store.UpdateWordlistContent(guid, w.Lines, w.Size); err != nil {
		return nil, err
	}
	return w, nil
}

// Content returns a wordlist's file bytes.
func (m *Manager) Content(guid string) ([]byte, *spraydb.Wordlist, error) {
	w, err := m.store.GetWordlistByGUID(guid)
	if err != nil {
		return nil, nil, err
	}
	b, err := os.ReadFile(m.Path(w))
	return b, w, err
}

// Delete removes a wordlist file and its metadata.
func (m *Manager) Delete(guid string) error {
	w, err := m.store.GetWordlistByGUID(guid)
	if err != nil {
		return err
	}
	_ = os.Remove(m.Path(w))
	return m.store.DeleteWordlist(guid)
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
