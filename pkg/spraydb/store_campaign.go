package spraydb

import (
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrNotFound is returned when a lookup matches no row.
var ErrNotFound = errors.New("spraydb: not found")

// CreateCampaign inserts a campaign, assigning a GUID and created_at if unset.
func (s *Store) CreateCampaign(c *Campaign) error {
	if c.GUID == "" {
		c.GUID = uuid.NewString()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	res, err := s.db.Exec(`INSERT INTO campaigns
		(guid, client_id, name, mode, domain, sprayer, method, profile, pool_id, status,
		 line_fmt, min_lines, max_lines, max_tries, total_jobs, created_by, notes,
		 created_at, started_at, ended_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.GUID, c.ClientID, c.Name, c.Mode, c.Domain, c.Sprayer, c.Method, c.Profile, c.PoolID,
		c.Status, c.LineFmt, c.MinLines, c.MaxLines, c.MaxTries, c.TotalJobs,
		c.CreatedBy, c.Notes, c.CreatedAt.Unix(), nullUnix(c.StartedAt), nullUnix(c.EndedAt))
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	return nil
}

func scanCampaign(sc interface{ Scan(...any) error }) (*Campaign, error) {
	var c Campaign
	var domain, method, createdBy, notes sql.NullString
	var created int64
	var started, ended sql.NullInt64
	err := sc.Scan(&c.ID, &c.GUID, &c.ClientID, &c.Name, &c.Mode, &domain, &c.Sprayer, &method,
		&c.Profile, &c.PoolID, &c.Status, &c.LineFmt, &c.MinLines, &c.MaxLines,
		&c.MaxTries, &c.TotalJobs, &createdBy, &notes, &created, &started, &ended)
	if err != nil {
		return nil, err
	}
	c.Domain, c.Method, c.CreatedBy, c.Notes = domain.String, method.String, createdBy.String, notes.String
	c.CreatedAt = time.Unix(created, 0)
	c.StartedAt, c.EndedAt = fromUnix(started), fromUnix(ended)
	return &c, nil
}

const campaignCols = `id, guid, client_id, name, mode, domain, sprayer, method, profile,
	pool_id, status, line_fmt, min_lines, max_lines, max_tries, total_jobs,
	created_by, notes, created_at, started_at, ended_at`

// GetCampaign returns a campaign by id.
func (s *Store) GetCampaign(id int64) (*Campaign, error) {
	row := s.db.QueryRow(`SELECT `+campaignCols+` FROM campaigns WHERE id = ?`, id)
	c, err := scanCampaign(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// GetCampaignByGUID returns a campaign by its GUID.
func (s *Store) GetCampaignByGUID(guid string) (*Campaign, error) {
	row := s.db.QueryRow(`SELECT `+campaignCols+` FROM campaigns WHERE guid = ?`, guid)
	c, err := scanCampaign(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return c, err
}

// ListCampaigns returns campaigns, newest first.
func (s *Store) ListCampaigns() ([]*Campaign, error) {
	rows, err := s.db.Query(`SELECT ` + campaignCols + ` FROM campaigns WHERE deleted_at IS NULL ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Campaign
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ResumableCampaignIDs returns the IDs of campaigns left in the running state by
// a previous process, so a restart can resume them automatically. Paused, draft
// and finished campaigns are not resumed.
func (s *Store) ResumableCampaignIDs() ([]int64, error) {
	rows, err := s.db.Query(`SELECT id FROM campaigns
		WHERE status=? AND deleted_at IS NULL ORDER BY id ASC`, CampaignRunning)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ListCampaignsByClient returns a client's campaigns, optionally restricted to a
// mode (e.g. tenant-recon), newest first.
func (s *Store) ListCampaignsByClient(clientID int64, mode string) ([]*Campaign, error) {
	q := `SELECT ` + campaignCols + ` FROM campaigns WHERE deleted_at IS NULL AND client_id=?`
	args := []any{clientID}
	if mode != "" {
		q += ` AND mode=?`
		args = append(args, mode)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Campaign
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetCampaignStatus updates status and optionally stamps started/ended.
func (s *Store) SetCampaignStatus(id int64, status string) error {
	now := time.Now().Unix()
	switch status {
	case CampaignRunning:
		_, err := s.db.Exec(`UPDATE campaigns SET status=?,
			started_at = COALESCE(started_at, ?) WHERE id=?`, status, now, id)
		return err
	case CampaignCompleted, CampaignFailed, CampaignCancelled:
		_, err := s.db.Exec(`UPDATE campaigns SET status=?, ended_at=? WHERE id=?`, status, now, id)
		return err
	default:
		_, err := s.db.Exec(`UPDATE campaigns SET status=? WHERE id=?`, status, id)
		return err
	}
}

// RenameCampaign updates a campaign's display name.
func (s *Store) RenameCampaign(id int64, name string) error {
	_, err := s.db.Exec(`UPDATE campaigns SET name=? WHERE id=?`, name, id)
	return err
}

// SetCampaignPool reassigns a campaign to a different spray pool. Intended for
// campaigns that are not running (draft or paused): the new pool takes effect
// the next time the campaign is started/resumed.
func (s *Store) SetCampaignPool(id, poolID int64) error {
	_, err := s.db.Exec(`UPDATE campaigns SET pool_id=? WHERE id=?`, poolID, id)
	return err
}

// PauseRunningCampaigns flips every campaign currently in the running state to
// paused, returning how many changed. Used on graceful shutdown and on startup
// recovery so a server that goes down mid-run leaves its campaigns paused
// (resumable from the UI) rather than cancelled or silently auto-resumed.
func (s *Store) PauseRunningCampaigns() (int64, error) {
	res, err := s.db.Exec(`UPDATE campaigns SET status=? WHERE status=? AND deleted_at IS NULL`,
		CampaignPaused, CampaignRunning)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteCampaign removes a campaign and its jobs (results/tenant rows are kept
// for the audit trail). Caller should ensure it is not currently running.
func (s *Store) DeleteCampaign(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM jobs WHERE campaign_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM campaigns WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// SoftDeleteCampaign hides a campaign from listings while keeping its data
// (used for campaigns that have already executed, so their results/history stay
// available). Idempotent.
func (s *Store) SoftDeleteCampaign(id int64) error {
	_, err := s.db.Exec(`UPDATE campaigns SET deleted_at=? WHERE id=?`, time.Now().Unix(), id)
	return err
}

// CampaignStatus returns just the status (cheap, polled by the orchestrator).
func (s *Store) CampaignStatus(id int64) (string, error) {
	var st string
	err := s.db.QueryRow(`SELECT status FROM campaigns WHERE id=?`, id).Scan(&st)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	return st, err
}

// SetCampaignTotalJobs records how many jobs the preparer produced.
func (s *Store) SetCampaignTotalJobs(id int64, n int) error {
	_, err := s.db.Exec(`UPDATE campaigns SET total_jobs=? WHERE id=?`, n, id)
	return err
}
