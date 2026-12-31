package spraydb

import (
	"database/sql"
	"time"
)

// GetCredential loads one credential by id (the O365 MFA check needs the stored
// user/domain/password).
func (s *Store) GetCredential(id int64) (*Credential, error) {
	var c Credential
	var created int64
	var isTor, falsePos, bypassMFA int
	var dom, usr, pwd, ip, inst, logTxt sql.NullString
	err := s.db.QueryRow(`SELECT id, created_at, campaign_id, domain, username, password, ip, is_tor, instance_id, log, false_positive, bypass_mfa
		FROM credentials WHERE id=?`, id).
		Scan(&c.ID, &created, &c.CampaignID, &dom, &usr, &pwd, &ip, &isTor, &inst, &logTxt, &falsePos, &bypassMFA)
	if err != nil {
		return nil, err
	}
	c.CreatedAt = time.Unix(created, 0)
	c.Domain, c.Username, c.Password, c.IP = dom.String, usr.String, pwd.String, ip.String
	c.IsTor, c.InstanceID, c.Log = isTor != 0, inst.String, logTxt.String
	c.FalsePositive = falsePos != 0
	c.BypassMFA = bypassMFA != 0
	return &c, nil
}

// SetCredentialMFAVerdict writes the MFA gap-matrix verdict onto the credential
// row: the authoritative false-positive and MFA-bypass flags shown on the
// Credentials screen. It is used by the O365 MFA check (the manual toggle uses
// SetCredentialFalsePositive instead, leaving bypass_mfa untouched).
func (s *Store) SetCredentialMFAVerdict(id int64, falsePositive, bypassMFA bool) error {
	_, err := s.db.Exec(`UPDATE credentials SET false_positive=?, bypass_mfa=? WHERE id=?`,
		b2i(falsePositive), b2i(bypassMFA), id)
	return err
}

// CreateMFACheck inserts a pending MFA check for a credential and returns its id.
func (s *Store) CreateMFACheck(credentialID, campaignID int64) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO mfa_checks (credential_id, campaign_id, status, created_at)
		VALUES (?,?,?,?)`, credentialID, campaignID, MFAPending, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// StartMFACheck marks a check running and records the Docker instance whose
// console log holds the run output.
func (s *Store) StartMFACheck(id int64, instanceID string) error {
	_, err := s.db.Exec(`UPDATE mfa_checks SET status=?, instance_id=?, started_at=? WHERE id=?`,
		MFARunning, instanceID, time.Now().Unix(), id)
	return err
}

// FinishMFACheck records the terminal status and parsed verdict of a check.
func (s *Store) FinishMFACheck(id int64, status string, credentialValid, falsePositive, bypassMFA bool, result, errMsg string) error {
	_, err := s.db.Exec(`UPDATE mfa_checks
		SET status=?, credential_valid=?, false_positive=?, bypass_mfa=?, result=?, error=?, ended_at=?
		WHERE id=?`,
		status, b2i(credentialValid), b2i(falsePositive), b2i(bypassMFA), result, errMsg, time.Now().Unix(), id)
	return err
}

// LatestMFACheck returns the most recent check for a credential, or nil.
func (s *Store) LatestMFACheck(credentialID int64) (*MFACheck, error) {
	row := s.db.QueryRow(`SELECT id, credential_id, campaign_id, status, instance_id,
		credential_valid, false_positive, bypass_mfa, result, error, created_at, started_at, ended_at
		FROM mfa_checks WHERE credential_id=? ORDER BY id DESC LIMIT 1`, credentialID)
	return scanMFACheck(row)
}

// GetMFACheck loads one check by id.
func (s *Store) GetMFACheck(id int64) (*MFACheck, error) {
	row := s.db.QueryRow(`SELECT id, credential_id, campaign_id, status, instance_id,
		credential_valid, false_positive, bypass_mfa, result, error, created_at, started_at, ended_at
		FROM mfa_checks WHERE id=?`, id)
	return scanMFACheck(row)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanMFACheck(row rowScanner) (*MFACheck, error) {
	var m MFACheck
	var created int64
	var started, ended sql.NullInt64
	var credValid, falsePos, bypassMFA int
	var inst, result, errMsg sql.NullString
	if err := row.Scan(&m.ID, &m.CredentialID, &m.CampaignID, &m.Status, &inst,
		&credValid, &falsePos, &bypassMFA, &result, &errMsg, &created, &started, &ended); err != nil {
		return nil, err
	}
	m.InstanceID, m.Result, m.Error = inst.String, result.String, errMsg.String
	m.CredentialValid, m.FalsePositive, m.BypassMFA = credValid != 0, falsePos != 0, bypassMFA != 0
	m.CreatedAt = time.Unix(created, 0)
	if started.Valid {
		t := time.Unix(started.Int64, 0)
		m.StartedAt = &t
	}
	if ended.Valid {
		t := time.Unix(ended.Int64, 0)
		m.EndedAt = &t
	}
	return &m, nil
}

// RecoverMFAChecksOnStartup cleans up MFA gap-matrix checks left pending or
// running by a crashed/restarted process: their containers are gone and the check
// subsystem is NOT a resumable queue, so (mirroring how campaigns are paused, not
// auto-resumed, after a restart) they are marked failed rather than continued. The
// operator re-runs them from the "Check MFA" button. This also unsticks the
// credential's "checking…" state and drops the dead check from the live console
// (which keys off a running mfa_checks row). Returns how many checks were failed.
func (s *Store) RecoverMFAChecksOnStartup() (int64, error) {
	res, err := s.db.Exec(`UPDATE mfa_checks
		SET status=?, error=?, ended_at=?
		WHERE status IN (?,?)`,
		MFAFailed, "interrupted by restart", time.Now().Unix(), MFAPending, MFARunning)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// FillMFAStatus attaches each credential's latest MFA-check status/instance to
// the transient fields read by the Credentials screen. Best-effort: a lookup
// error leaves that credential's fields empty.
func (s *Store) FillMFAStatus(creds []*Credential) {
	for _, c := range creds {
		m, err := s.LatestMFACheck(c.ID)
		if err != nil || m == nil {
			continue
		}
		c.MFACheckStatus = m.Status
		c.MFACheckInstanceID = m.InstanceID
		c.MFACredentialValid = m.CredentialValid
		if m.EndedAt != nil {
			c.MFACheckedAt = *m.EndedAt
		} else {
			c.MFACheckedAt = m.CreatedAt
		}
	}
}
