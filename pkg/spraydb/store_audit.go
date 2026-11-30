package spraydb

import (
	"database/sql"
	"time"
)

// InsertExternalCall merges one audited outbound call into the local trail.
// Idempotent on (instance_id, src_rowid): re-syncing a container's audit DB
// never duplicates rows. Returns true when a new row was inserted.
func (s *Store) InsertExternalCall(c *ExternalCall) (bool, error) {
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	res, err := s.db.Exec(`INSERT OR IGNORE INTO external_calls
		(created_at, instance_id, host_id, campaign_id, job_id, provider, context,
		 method, url, remote_ip, status_code, duration_ms, req_headers, req_payload,
		 resp_payload, error, src_rowid)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.CreatedAt.Unix(), c.InstanceID, c.HostID, c.CampaignID, c.JobID, c.Provider,
		c.Context, c.Method, c.URL, c.RemoteIP, c.StatusCode, c.DurationMS,
		c.ReqHeaders, c.ReqPayload, c.RespPayload, c.Error, c.SrcRowID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ExternalCallFilter narrows an external-calls listing (zero fields = no filter).
type ExternalCallFilter struct {
	InstanceID string
	CampaignID int64
	JobID      int64
	Provider   string
	Limit      int
	Offset     int
}

const extCallCols = `id, created_at, instance_id, host_id, campaign_id, job_id,
	provider, context, method, url, remote_ip, status_code, duration_ms,
	req_headers, req_payload, resp_payload, error, src_rowid`

// ListExternalCalls returns audited calls newest first, applying the filter.
func (s *Store) ListExternalCalls(f ExternalCallFilter) ([]*ExternalCall, error) {
	q := `SELECT ` + extCallCols + ` FROM external_calls WHERE 1=1`
	var args []any
	if f.InstanceID != "" {
		q += ` AND instance_id=?`
		args = append(args, f.InstanceID)
	}
	if f.CampaignID != 0 {
		q += ` AND campaign_id=?`
		args = append(args, f.CampaignID)
	}
	if f.JobID != 0 {
		q += ` AND job_id=?`
		args = append(args, f.JobID)
	}
	if f.Provider != "" {
		q += ` AND provider=?`
		args = append(args, f.Provider)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	if f.Limit > 0 {
		q += ` LIMIT ?`
		args = append(args, f.Limit)
		if f.Offset > 0 {
			q += ` OFFSET ?`
			args = append(args, f.Offset)
		}
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ExternalCall
	for rows.Next() {
		c, err := scanExternalCall(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DistinctInstances lists the Docker instance IDs seen in the audit trail
// (for the UI's instance filter), newest activity first.
func (s *Store) DistinctInstances() ([]string, error) {
	rows, err := s.db.Query(`SELECT instance_id FROM external_calls
		WHERE instance_id IS NOT NULL AND instance_id <> ''
		GROUP BY instance_id ORDER BY MAX(created_at) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func scanExternalCall(sc interface{ Scan(...any) error }) (*ExternalCall, error) {
	var c ExternalCall
	var created int64
	var instance, provider, context, method, url, remoteIP sql.NullString
	var reqH, reqP, respP, errMsg, srcRow sql.NullString
	var status, dur sql.NullInt64
	err := sc.Scan(&c.ID, &created, &instance, &c.HostID, &c.CampaignID, &c.JobID,
		&provider, &context, &method, &url, &remoteIP, &status, &dur,
		&reqH, &reqP, &respP, &errMsg, &srcRow)
	if err != nil {
		return nil, err
	}
	c.CreatedAt = time.Unix(created, 0)
	c.InstanceID, c.Provider, c.Context = instance.String, provider.String, context.String
	c.Method, c.URL, c.RemoteIP = method.String, url.String, remoteIP.String
	c.ReqHeaders, c.ReqPayload, c.RespPayload = reqH.String, reqP.String, respP.String
	c.Error, c.SrcRowID = errMsg.String, srcRow.String
	c.StatusCode, c.DurationMS = int(status.Int64), int(dur.Int64)
	return &c, nil
}
