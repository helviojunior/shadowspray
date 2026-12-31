package spraydb

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// CreateClient inserts a client.
func (s *Store) CreateClient(c *Client) error {
	if c.GUID == "" {
		c.GUID = uuid.NewString()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	dom, _ := json.Marshal(c.Domains)
	res, err := s.db.Exec(`INSERT INTO clients (guid, name, domains, created_at, mfa_legacy_authoritative)
		VALUES (?,?,?,?,?)`, c.GUID, c.Name, string(dom), c.CreatedAt.Unix(), b2i(c.MFALegacyAuthoritative))
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	return nil
}

func scanClient(sc interface{ Scan(...any) error }) (*Client, error) {
	var c Client
	var dom sql.NullString
	var created int64
	var legacyAuth int
	if err := sc.Scan(&c.ID, &c.GUID, &c.Name, &dom, &created, &legacyAuth); err != nil {
		return nil, err
	}
	c.CreatedAt = time.Unix(created, 0)
	c.MFALegacyAuthoritative = legacyAuth != 0
	if dom.String != "" {
		_ = json.Unmarshal([]byte(dom.String), &c.Domains)
	}
	return &c, nil
}

// ListClients returns all clients, newest first.
func (s *Store) ListClients() ([]*Client, error) {
	rows, err := s.db.Query(`SELECT id, guid, name, domains, created_at, mfa_legacy_authoritative FROM clients ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Client
	for rows.Next() {
		c, err := scanClient(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetClientByGUID returns one client.
func (s *Store) GetClientByGUID(guid string) (*Client, error) {
	row := s.db.QueryRow(`SELECT id, guid, name, domains, created_at, mfa_legacy_authoritative FROM clients WHERE guid=?`, guid)
	c, err := scanClient(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// GetClient returns a client by id.
func (s *Store) GetClient(id int64) (*Client, error) {
	row := s.db.QueryRow(`SELECT id, guid, name, domains, created_at, mfa_legacy_authoritative FROM clients WHERE id=?`, id)
	c, err := scanClient(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// AddClientDomains merges new domains into a client's domain list
// (case-insensitive dedup) and returns how many were added. Used by recon to
// register a tenant's related domains on the client automatically.
func (s *Store) AddClientDomains(id int64, domains []string) (int, error) {
	if len(domains) == 0 {
		return 0, nil
	}
	c, err := s.GetClient(id)
	if err != nil {
		return 0, err
	}
	have := map[string]bool{}
	for _, d := range c.Domains {
		have[strings.ToLower(strings.TrimSpace(d))] = true
	}
	added := 0
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || have[d] {
			continue
		}
		have[d] = true
		c.Domains = append(c.Domains, d)
		added++
	}
	if added == 0 {
		return 0, nil
	}
	return added, s.UpdateClient(c)
}

// UpdateClient updates a client's name/domains (by GUID).
func (s *Store) UpdateClient(c *Client) error {
	dom, _ := json.Marshal(c.Domains)
	_, err := s.db.Exec(`UPDATE clients SET name=?, domains=?, mfa_legacy_authoritative=? WHERE guid=?`,
		c.Name, string(dom), b2i(c.MFALegacyAuthoritative), c.GUID)
	return err
}

// DeleteClient removes a client by GUID.
func (s *Store) DeleteClient(guid string) error {
	_, err := s.db.Exec(`DELETE FROM clients WHERE guid=?`, guid)
	return err
}
