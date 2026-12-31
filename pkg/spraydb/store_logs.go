package spraydb

import (
	"database/sql"
	"time"
)

// JobLog is one appended chunk of a job's container console output.
type JobLog struct {
	ID         int64
	JobID      int64
	CampaignID int64
	InstanceID string
	CreatedAt  time.Time
	Stream     string // "stdout" | "stderr" | "system"
	Chunk      string
}

// AppendJobLog stores one output chunk and returns its monotonic id (used by the
// live console to tail from where it left off).
func (s *Store) AppendJobLog(jobID, campaignID int64, instanceID, stream, chunk string) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO job_logs
		(job_id, campaign_id, instance_id, created_at, stream, chunk)
		VALUES (?,?,?,?,?,?)`,
		jobID, campaignID, instanceID, time.Now().Unix(), stream, chunk)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const jobLogCols = `id, job_id, campaign_id, instance_id, created_at, stream, chunk`

func (s *Store) queryJobLogs(q string, args ...any) ([]*JobLog, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*JobLog
	for rows.Next() {
		var l JobLog
		var inst, stream sql.NullString
		var created int64
		if err := rows.Scan(&l.ID, &l.JobID, &l.CampaignID, &inst, &created, &stream, &l.Chunk); err != nil {
			return nil, err
		}
		l.InstanceID, l.Stream = inst.String, stream.String
		l.CreatedAt = time.Unix(created, 0)
		out = append(out, &l)
	}
	return out, rows.Err()
}

// TailJobLog returns a job's output chunks with id > afterID (afterID 0 = from
// the start), oldest first. Poll with the last returned id for a live console.
func (s *Store) TailJobLog(jobID, afterID int64, limit int) ([]*JobLog, error) {
	if limit <= 0 {
		limit = 1000
	}
	return s.queryJobLogs(`SELECT `+jobLogCols+` FROM job_logs
		WHERE job_id=? AND id>? ORDER BY id ASC LIMIT ?`, jobID, afterID, limit)
}

// GlobalTail returns output chunks across jobs with id > afterID, oldest first —
// the aggregated console. campaignID > 0 scopes to one campaign's FULL history
// (all statuses). Otherwise runningOnly restricts to jobs currently running.
func (s *Store) GlobalTail(afterID int64, runningOnly bool, campaignID int64, limit int) ([]*JobLog, error) {
	if limit <= 0 {
		limit = 1000
	}
	if campaignID > 0 {
		return s.queryJobLogs(`SELECT `+jobLogCols+` FROM job_logs
			WHERE id>? AND campaign_id=? ORDER BY id ASC LIMIT ?`, afterID, campaignID, limit)
	}
	if runningOnly {
		// Live console: output of jobs currently running PLUS MFA gap-matrix checks
		// currently running. MFA checks stream under job id 0 (they run outside the
		// job queue), so they are matched by their instance id instead of a job join.
		return s.queryJobLogs(`SELECT l.id, l.job_id, l.campaign_id, l.instance_id,
			l.created_at, l.stream, l.chunk FROM job_logs l
			WHERE l.id>? AND (
				l.job_id IN (SELECT id FROM jobs WHERE status=?)
				OR l.instance_id IN (
					SELECT instance_id FROM mfa_checks
					WHERE status=? AND instance_id IS NOT NULL AND instance_id<>'')
			) ORDER BY l.id ASC LIMIT ?`,
			afterID, JobRunning, MFARunning, limit)
	}
	return s.queryJobLogs(`SELECT `+jobLogCols+` FROM job_logs
		WHERE id>? ORDER BY id ASC LIMIT ?`, afterID, limit)
}

// RunningInstances returns the Docker instance ids of jobs currently running
// (that have emitted at least one log line), newest-active first — the set of
// live containers for the console's instance tabs.
func (s *Store) RunningInstances() ([]string, error) {
	rows, err := s.db.Query(`SELECT l.instance_id, MAX(l.id) AS last
		FROM job_logs l JOIN jobs j ON j.id = l.job_id
		WHERE j.status=? AND l.instance_id IS NOT NULL AND l.instance_id<>''
		GROUP BY l.instance_id ORDER BY last DESC`, JobRunning)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var inst string
		var last int64
		if err := rows.Scan(&inst, &last); err != nil {
			return nil, err
		}
		out = append(out, inst)
	}
	return out, rows.Err()
}

// InstanceTail returns the full console output of one Docker instance (all
// chunks for instance_id), oldest first, after afterID — the complete log of a
// single container run, used by the "view full log" link.
func (s *Store) InstanceTail(instanceID string, afterID int64, limit int) ([]*JobLog, error) {
	if limit <= 0 {
		limit = 20000
	}
	return s.queryJobLogs(`SELECT `+jobLogCols+` FROM job_logs
		WHERE id>? AND instance_id=? ORDER BY id ASC LIMIT ?`, afterID, instanceID, limit)
}

// InstanceInfo describes a live container for the console tabs: its instance id
// plus the campaign/mode it is running (so the UI can label the job type).
type InstanceInfo struct {
	Instance string `json:"instance"`
	Mode     string `json:"mode"`
	Campaign int64  `json:"campaign"`
	Name     string `json:"name"`
}

// RunningInstancesInfo is RunningInstances enriched with each instance's
// campaign mode (spray / user-enum / credential / tenant-recon) and name.
func (s *Store) RunningInstancesInfo() ([]InstanceInfo, error) {
	// Two live sources: queue jobs (joined to their campaign for the mode/name) and
	// MFA gap-matrix checks (job id 0, keyed by instance id, labelled "mfa-check").
	rows, err := s.db.Query(`SELECT instance, last, mode, campaign, name FROM (
			SELECT l.instance_id AS instance, MAX(l.id) AS last, c.mode AS mode,
				j.campaign_id AS campaign, c.name AS name
			FROM job_logs l
			JOIN jobs j ON j.id = l.job_id
			JOIN campaigns c ON c.id = j.campaign_id
			WHERE j.status=? AND l.instance_id IS NOT NULL AND l.instance_id<>''
			GROUP BY l.instance_id
			UNION ALL
			SELECT l.instance_id AS instance, MAX(l.id) AS last, 'mfa-check' AS mode,
				m.campaign_id AS campaign, c.name AS name
			FROM job_logs l
			JOIN mfa_checks m ON m.instance_id = l.instance_id
			LEFT JOIN campaigns c ON c.id = m.campaign_id
			WHERE m.status=? AND l.instance_id IS NOT NULL AND l.instance_id<>''
			GROUP BY l.instance_id
		) ORDER BY last DESC`, JobRunning, MFARunning)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InstanceInfo
	for rows.Next() {
		var ii InstanceInfo
		var last int64
		var mode, name sql.NullString
		if err := rows.Scan(&ii.Instance, &last, &mode, &ii.Campaign, &name); err != nil {
			return nil, err
		}
		ii.Mode, ii.Name = mode.String, name.String
		out = append(out, ii)
	}
	return out, rows.Err()
}

// PruneJobLogs deletes a campaign's console output (housekeeping after export).
func (s *Store) PruneJobLogs(campaignID int64) error {
	_, err := s.db.Exec(`DELETE FROM job_logs WHERE campaign_id=?`, campaignID)
	return err
}
