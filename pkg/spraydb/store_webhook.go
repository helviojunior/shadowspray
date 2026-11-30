package spraydb

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Webhook event names.
const (
	EventCredentialFound   = "credential_found"
	EventCampaignCompleted = "campaign_completed"
)

// CreateWebhook inserts a webhook.
func (s *Store) CreateWebhook(w *Webhook) error {
	if w.GUID == "" {
		w.GUID = uuid.NewString()
	}
	if w.CreatedAt.IsZero() {
		w.CreatedAt = time.Now()
	}
	if w.Event == "" {
		w.Event = EventCredentialFound
	}
	if w.Method == "" {
		w.Method = "POST"
	}
	if w.ContentType == "" {
		w.ContentType = "application/json"
	}
	rec, _ := json.Marshal(w.Recipients)
	hdr, _ := json.Marshal(w.Headers)
	res, err := s.db.Exec(`INSERT INTO webhooks
		(guid, name, enabled, event, url, method, content_type, body_template, recipients, headers, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		w.GUID, w.Name, b2i(w.Enabled), w.Event, w.URL, w.Method, w.ContentType,
		w.BodyTemplate, string(rec), string(hdr), w.CreatedAt.Unix())
	if err != nil {
		return err
	}
	w.ID, _ = res.LastInsertId()
	return nil
}

const webhookCols = `id, guid, name, enabled, event, url, method, content_type,
	body_template, recipients, headers, created_at`

func scanWebhook(sc interface{ Scan(...any) error }) (*Webhook, error) {
	var w Webhook
	var enabled int
	var body, rec, hdr sql.NullString
	var created int64
	if err := sc.Scan(&w.ID, &w.GUID, &w.Name, &enabled, &w.Event, &w.URL, &w.Method,
		&w.ContentType, &body, &rec, &hdr, &created); err != nil {
		return nil, err
	}
	w.Enabled = enabled != 0
	w.BodyTemplate = body.String
	w.CreatedAt = time.Unix(created, 0)
	if rec.String != "" {
		_ = json.Unmarshal([]byte(rec.String), &w.Recipients)
	}
	if hdr.String != "" {
		_ = json.Unmarshal([]byte(hdr.String), &w.Headers)
	}
	return &w, nil
}

// ListWebhooks returns all webhooks.
func (s *Store) ListWebhooks() ([]*Webhook, error) {
	rows, err := s.db.Query(`SELECT ` + webhookCols + ` FROM webhooks ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Webhook
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// GetWebhookByGUID returns one webhook.
func (s *Store) GetWebhookByGUID(guid string) (*Webhook, error) {
	row := s.db.QueryRow(`SELECT `+webhookCols+` FROM webhooks WHERE guid=?`, guid)
	w, err := scanWebhook(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return w, err
}

// ListWebhooksForEvent returns the enabled webhooks subscribed to an event.
func (s *Store) ListWebhooksForEvent(event string) ([]*Webhook, error) {
	rows, err := s.db.Query(`SELECT `+webhookCols+` FROM webhooks WHERE enabled=1 AND event=?`, event)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Webhook
	for rows.Next() {
		w, err := scanWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// UpdateWebhook updates a webhook (by GUID).
func (s *Store) UpdateWebhook(w *Webhook) error {
	rec, _ := json.Marshal(w.Recipients)
	hdr, _ := json.Marshal(w.Headers)
	_, err := s.db.Exec(`UPDATE webhooks SET name=?, enabled=?, event=?, url=?, method=?,
		content_type=?, body_template=?, recipients=?, headers=? WHERE guid=?`,
		w.Name, b2i(w.Enabled), w.Event, w.URL, w.Method, w.ContentType, w.BodyTemplate,
		string(rec), string(hdr), w.GUID)
	return err
}

// DeleteWebhook removes a webhook by GUID.
func (s *Store) DeleteWebhook(guid string) error {
	_, err := s.db.Exec(`DELETE FROM webhooks WHERE guid=?`, guid)
	return err
}
