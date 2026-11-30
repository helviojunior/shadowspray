package spraydb

import (
	"database/sql"
	"encoding/json"
	"errors"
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
	res, err := s.db.Exec(`INSERT INTO clients (guid, name, domains, created_at)
		VALUES (?,?,?,?)`, c.GUID, c.Name, string(dom), c.CreatedAt.Unix())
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
	if err := sc.Scan(&c.ID, &c.GUID, &c.Name, &dom, &created); err != nil {
		return nil, err
	}
	c.CreatedAt = time.Unix(created, 0)
	if dom.String != "" {
		_ = json.Unmarshal([]byte(dom.String), &c.Domains)
	}
	return &c, nil
}

// ListClients returns all clients, newest first.
func (s *Store) ListClients() ([]*Client, error) {
	rows, err := s.db.Query(`SELECT id, guid, name, domains, created_at FROM clients ORDER BY name`)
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
	row := s.db.QueryRow(`SELECT id, guid, name, domains, created_at FROM clients WHERE guid=?`, guid)
	c, err := scanClient(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// UpdateClient updates a client's name/domains (by GUID).
func (s *Store) UpdateClient(c *Client) error {
	dom, _ := json.Marshal(c.Domains)
	_, err := s.db.Exec(`UPDATE clients SET name=?, domains=? WHERE guid=?`, c.Name, string(dom), c.GUID)
	return err
}

// DeleteClient removes a client by GUID.
func (s *Store) DeleteClient(guid string) error {
	_, err := s.db.Exec(`DELETE FROM clients WHERE guid=?`, guid)
	return err
}
