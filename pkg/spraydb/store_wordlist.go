package spraydb

import (
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Wordlist sources.
const (
	WordlistUpload = "upload"
	WordlistURL    = "url"
	WordlistInline = "inline" // content edited manually in the inline editor
)

// Wordlist kinds (what the list contains / which campaign mode it feeds).
const (
	WordlistUsers     = "users"     // usernames/emails — user enumeration & spray
	WordlistPasswords = "passwords" // passwords — spray
	WordlistCreds     = "creds"     // user:password pairs — spray (tried first)
)

// CreateWordlist inserts a wordlist's metadata.
func (s *Store) CreateWordlist(w *Wordlist) error {
	if w.GUID == "" {
		w.GUID = uuid.NewString()
	}
	if w.CreatedAt.IsZero() {
		w.CreatedAt = time.Now()
	}
	if w.Source == "" {
		w.Source = WordlistUpload
	}
	if w.Kind == "" {
		w.Kind = WordlistUsers
	}
	res, err := s.db.Exec(`INSERT INTO wordlists
		(guid, name, kind, source, url, filename, lines, size, created_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		w.GUID, w.Name, w.Kind, w.Source, w.URL, w.Filename, w.Lines, w.Size, w.CreatedAt.Unix())
	if err != nil {
		return err
	}
	w.ID, _ = res.LastInsertId()
	return nil
}

const wordlistCols = `id, guid, name, kind, source, url, filename, lines, size, created_at`

func scanWordlist(sc interface{ Scan(...any) error }) (*Wordlist, error) {
	var w Wordlist
	var url sql.NullString
	var created int64
	if err := sc.Scan(&w.ID, &w.GUID, &w.Name, &w.Kind, &w.Source, &url, &w.Filename, &w.Lines, &w.Size, &created); err != nil {
		return nil, err
	}
	w.URL = url.String
	w.CreatedAt = time.Unix(created, 0)
	return &w, nil
}

// ListWordlists returns all wordlists, newest first.
func (s *Store) ListWordlists() ([]*Wordlist, error) {
	rows, err := s.db.Query(`SELECT ` + wordlistCols + ` FROM wordlists ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Wordlist
	for rows.Next() {
		w, err := scanWordlist(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// GetWordlistByGUID returns one wordlist.
func (s *Store) GetWordlistByGUID(guid string) (*Wordlist, error) {
	row := s.db.QueryRow(`SELECT `+wordlistCols+` FROM wordlists WHERE guid=?`, guid)
	w, err := scanWordlist(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return w, err
}

// UpdateWordlistContent updates the recorded line count and byte size after a
// wordlist's file content was rewritten by the inline editor, and flips the
// source to "inline" (an edited list is no longer the original upload/URL).
func (s *Store) UpdateWordlistContent(guid string, lines int, size int64) error {
	_, err := s.db.Exec(`UPDATE wordlists SET lines=?, size=?, source=? WHERE guid=?`,
		lines, size, WordlistInline, guid)
	return err
}

// DeleteWordlist removes a wordlist's metadata by GUID.
func (s *Store) DeleteWordlist(guid string) error {
	_, err := s.db.Exec(`DELETE FROM wordlists WHERE guid=?`, guid)
	return err
}
