package spraydb

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

const jobCols = `id, campaign_id, idx, target_file, content, status, attempt,
	host_id, instance_id, src_ip, is_tor_ip, error, summary, created_at,
	started_at, ended_at, heartbeat_at`

func scanJob(sc interface{ Scan(...any) error }) (*Job, error) {
	var j Job
	var instance, srcIP, errMsg, summary sql.NullString
	var isTor int
	var created int64
	var started, ended, hb sql.NullInt64
	err := sc.Scan(&j.ID, &j.CampaignID, &j.Index, &j.TargetFile, &j.Content,
		&j.Status, &j.Attempt, &j.HostID, &instance, &srcIP, &isTor, &errMsg, &summary,
		&created, &started, &ended, &hb)
	if err != nil {
		return nil, err
	}
	j.InstanceID, j.SrcIP, j.Error, j.Summary = instance.String, srcIP.String, errMsg.String, summary.String
	j.IsTorIP = isTor != 0
	j.CreatedAt = time.Unix(created, 0)
	j.StartedAt, j.EndedAt, j.HeartbeatAt = fromUnix(started), fromUnix(ended), fromUnix(hb)
	return &j, nil
}

// CreateJobs bulk-inserts the jobs a preparer produced for a campaign, in one
// transaction. Index/TargetFile must be set by the caller.
func (s *Store) CreateJobs(jobs []*Job) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO jobs
		(campaign_id, idx, target_file, content, status, attempt, created_at)
		VALUES (?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().Unix()
	for _, j := range jobs {
		if j.Status == "" {
			j.Status = JobPending
		}
		res, err := stmt.Exec(j.CampaignID, j.Index, j.TargetFile, j.Content, j.Status, j.Attempt, now)
		if err != nil {
			return err
		}
		j.ID, _ = res.LastInsertId()
		j.CreatedAt = time.Unix(now, 0)
	}
	return tx.Commit()
}

// GetJob returns a job by id.
func (s *Store) GetJob(id int64) (*Job, error) {
	row := s.db.QueryRow(`SELECT `+jobCols+` FROM jobs WHERE id=?`, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// ListJobs returns jobs ordered by index; filter by status when statuses is
// non-empty. campaignID 0 returns jobs across all campaigns (newest first).
func (s *Store) ListJobs(campaignID int64, statuses ...string) ([]*Job, error) {
	q := `SELECT ` + jobCols + ` FROM jobs`
	var args []any
	var conds []string
	if campaignID != 0 {
		conds = append(conds, `campaign_id=?`)
		args = append(args, campaignID)
	}
	if len(statuses) > 0 {
		conds = append(conds, `status IN (`+placeholders(len(statuses))+`)`)
		for _, st := range statuses {
			args = append(args, st)
		}
	}
	if len(conds) > 0 {
		q += ` WHERE ` + strings.Join(conds, " AND ")
	}
	if campaignID != 0 {
		q += ` ORDER BY idx ASC`
	} else {
		q += ` ORDER BY campaign_id DESC, idx ASC`
	}
	return s.queryJobs(q, args...)
}

// jobOrder sorts jobs for the global Jobs screen: running first, then pending,
// then failed/cancelled/completed, and within a status by campaign and index.
// It mirrors the ordering the UI used to do client-side.
const jobOrder = `ORDER BY CASE status
		WHEN 'running' THEN 0 WHEN 'pending' THEN 1
		WHEN 'failed' THEN 2 WHEN 'cancelled' THEN 3
		WHEN 'completed' THEN 4 ELSE 9 END,
	campaign_id ASC, idx ASC`

// ListJobsPage returns one page of jobs for the Jobs screen (infinite scroll),
// ordered by jobOrder. campaignID 0 spans all campaigns. When statuses is
// non-empty the page is restricted to those statuses; otherwise, when
// hideFinished is set, terminal jobs (completed/failed/cancelled) are excluded
// (the default "active jobs" view). limit<=0 falls back to a single large page.
func (s *Store) ListJobsPage(campaignID int64, statuses []string, hideFinished bool, limit, offset int) ([]*Job, error) {
	q := `SELECT ` + jobCols + ` FROM jobs`
	var args []any
	var conds []string
	if campaignID != 0 {
		conds = append(conds, `campaign_id=?`)
		args = append(args, campaignID)
	}
	if len(statuses) > 0 {
		conds = append(conds, `status IN (`+placeholders(len(statuses))+`)`)
		for _, st := range statuses {
			args = append(args, st)
		}
	} else if hideFinished {
		conds = append(conds, `status NOT IN (?, ?, ?)`)
		args = append(args, JobCompleted, JobFailed, JobCancelled)
	}
	if len(conds) > 0 {
		q += ` WHERE ` + strings.Join(conds, " AND ")
	}
	q += ` ` + jobOrder
	if limit <= 0 {
		limit = 100000
	}
	q += ` LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	return s.queryJobs(q, args...)
}

// ClaimNextJob atomically picks the oldest pending job (optionally restricted to
// a campaign; campaignID 0 = any) and marks it running on hostID. Returns
// (nil, nil) when the queue is empty. Safe because the store uses a single
// connection, serialising the select+update.
func (s *Store) ClaimNextJob(campaignID, hostID int64) (*Job, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	q := `SELECT ` + jobCols + ` FROM jobs WHERE status=?`
	args := []any{JobPending}
	if campaignID != 0 {
		q += ` AND campaign_id=?`
		args = append(args, campaignID)
	}
	q += ` ORDER BY attempt ASC, idx ASC LIMIT 1`
	j, err := scanJob(tx.QueryRow(q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if _, err := tx.Exec(`UPDATE jobs SET status=?, host_id=?, started_at=?, heartbeat_at=? WHERE id=?`,
		JobRunning, hostID, now.Unix(), now.Unix(), j.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	j.Status, j.HostID, j.StartedAt, j.HeartbeatAt = JobRunning, hostID, &now, &now
	return j, nil
}

// SetJobInstance records the ephemeral Docker instance UUID assigned to a job
// (generated by the orchestrator, injected into the container, and stamped on
// every audit row the container produces).
func (s *Store) SetJobInstance(jobID int64, instanceID string) error {
	_, err := s.db.Exec(`UPDATE jobs SET instance_id=? WHERE id=?`, instanceID, jobID)
	return err
}

// Heartbeat refreshes a running job's liveness stamp.
func (s *Store) Heartbeat(jobID int64) error {
	_, err := s.db.Exec(`UPDATE jobs SET heartbeat_at=? WHERE id=?`, time.Now().Unix(), jobID)
	return err
}

// FinishJob records a terminal outcome (completed/failed/cancelled) with the
// source IP, Tor flag, error and summary.
func (s *Store) FinishJob(jobID int64, status, srcIP string, isTor bool, errMsg, summary string) error {
	_, err := s.db.Exec(`UPDATE jobs SET status=?, src_ip=?, is_tor_ip=?, error=?,
		summary=?, ended_at=? WHERE id=?`,
		status, srcIP, b2i(isTor), errMsg, summary, time.Now().Unix(), jobID)
	return err
}

// UpdateJobContent rewrites a job's spray file content (email:password lines).
// Used by the lockout-retry path to drop already-confirmed credentials from the
// block so a hit is not re-sprayed on the next attempt.
func (s *Store) UpdateJobContent(jobID int64, content string) error {
	_, err := s.db.Exec(`UPDATE jobs SET content=? WHERE id=?`, content, jobID)
	return err
}

// RequeueJob bumps the attempt counter and returns a job to the pending queue
// (used by retries and the watchdog). The instance ID is cleared so a pending
// job never carries the dead container's instance.
func (s *Store) RequeueJob(jobID int64) error {
	_, err := s.db.Exec(`UPDATE jobs SET status=?, attempt=attempt+1, host_id=0,
		instance_id=NULL, started_at=NULL, ended_at=NULL, heartbeat_at=NULL WHERE id=?`, JobPending, jobID)
	return err
}

// RequeueCampaignJobs resets a campaign's failed/cancelled jobs back to pending
// (fresh attempt) so a restart re-runs them. Returns how many were requeued.
func (s *Store) RequeueCampaignJobs(campaignID int64) (int64, error) {
	res, err := s.db.Exec(`UPDATE jobs SET status=?, attempt=0, host_id=0,
		instance_id=NULL, src_ip=NULL, error=NULL, summary=NULL,
		started_at=NULL, ended_at=NULL, heartbeat_at=NULL
		WHERE campaign_id=? AND status IN (?, ?)`,
		JobPending, campaignID, JobFailed, JobCancelled)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RecoverJobsOnStartup cleans up after a crashed or restarted process whose
// containers are gone: every job left running is reset to pending (attempt kept —
// a restart is not the job's own failure), and every pending job's stale instance
// ID is cleared so no pending job shows a dead container. Returns how many jobs
// were requeued from running, and how many pending instance IDs were cleared.
func (s *Store) RecoverJobsOnStartup() (requeued, cleared int64, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	rq, err := tx.Exec(`UPDATE jobs SET status=?, host_id=0, instance_id=NULL,
		started_at=NULL, ended_at=NULL, heartbeat_at=NULL
		WHERE status=?`, JobPending, JobRunning)
	if err != nil {
		return 0, 0, err
	}
	// Clear any remaining pending instance IDs (e.g. jobs requeued by an older
	// build that did not clear them).
	cl, err := tx.Exec(`UPDATE jobs SET instance_id=NULL
		WHERE status=? AND instance_id IS NOT NULL AND instance_id<>''`, JobPending)
	if err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	requeued, _ = rq.RowsAffected()
	cleared, _ = cl.RowsAffected()
	return requeued, cleared, nil
}

// CancelOrphanJobs cancels non-terminal (pending/running) jobs whose campaign no
// longer exists or was deleted (hard-deleted row, or soft-deleted via deleted_at):
// nothing will ever run them, so they would sit in the queue forever. They are
// marked cancelled (terminal) rather than removed, keeping the audit trail.
// Returns how many jobs were cancelled.
func (s *Store) CancelOrphanJobs() (int64, error) {
	res, err := s.db.Exec(`UPDATE jobs
		SET status=?, instance_id=NULL, error=?, ended_at=?
		WHERE status IN (?,?)
		AND campaign_id NOT IN (SELECT id FROM campaigns WHERE deleted_at IS NULL)`,
		JobCancelled, "campaign removed", time.Now().Unix(), JobPending, JobRunning)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ReconcileOrphans returns running jobs whose heartbeat is older than the
// cutoff (crash/reboot). The orchestrator decides retry vs. give up.
func (s *Store) ReconcileOrphans(cutoff time.Time) ([]*Job, error) {
	return s.queryJobs(`SELECT `+jobCols+` FROM jobs
		WHERE status=? AND (heartbeat_at IS NULL OR heartbeat_at < ?)`,
		JobRunning, cutoff.Unix())
}

// JobStats counts a campaign's jobs by status.
func (s *Store) JobStats(campaignID int64) (map[string]int, error) {
	rows, err := s.db.Query(`SELECT status, COUNT(*) FROM jobs WHERE campaign_id=? GROUP BY status`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, rows.Err()
}

func (s *Store) queryJobs(q string, args ...any) ([]*Job, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, 0, n*2-1)
	for i := 0; i < n; i++ {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '?')
	}
	return string(b)
}
