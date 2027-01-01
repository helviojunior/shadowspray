package spraydb

import (
	"database/sql"
	"time"
)

// email_status is a derived roster of the single authoritative LAST status of
// every e-mail. ReconcileEmailStatus rebuilds it from credentials + tried_logins
// applying this precedence, per e-mail (username@domain):
//
//  1. a found credential makes the e-mail Valid — final and authoritative, no
//     matter what any later attempt says;
//  2. otherwise a password-spray / credential-stuffing verdict (a row that
//     carries a password) decides exists / does-not-exist — it OVERRIDES the
//     user-enumeration verdict;
//  3. otherwise the user-enumeration verdict (a password-less existence probe)
//     decides;
//  4. otherwise the e-mail is Unknown (seen but never conclusively classified).
//
// Within a tier, "exists" evidence beats "does not exist" (a wrong-password or
// locked response proves the account is real), and the most recent determining
// row supplies the stored metadata (IP, date, campaign, method, password).

// reconcileInsertSQL builds the INSERT...SELECT that (re)derives email_status
// rows from credentials + tried_logins in a single statement. It replaced a
// scan-and-accumulate Go loop that held one struct per e-mail in memory
// (millions of rows on a busy tenant), which made this the app's largest
// allocation and, with temp_store=MEMORY, its biggest OOM risk. Everything now
// happens inside SQLite: the precedence documented above is encoded as a per-row
// tier, and ROW_NUMBER picks, per username@domain, the highest-precedence tier
// and within it the most recent row. idx_tried_dom_user_created feeds the
// ordering. Validated row-for-row against a production snapshot as identical to
// the old loop.
//
// When scoped is true the source is restricted to ONE username@domain, so only
// that e-mail's row is rebuilt (bind params: domain, username, domain, username,
// updated_at). Otherwise it rebuilds every e-mail (one bind param: updated_at).
// Winner selection is per-(domain,username), so the scoped result for a user is
// identical to what the full rebuild would produce for that same user. Plain
// equality (not IFNULL) on domain/username keeps the filter sargable so it seeks
// idx_tried_dom_user_created / the email_status unique index instead of scanning.
func reconcileInsertSQL(scoped bool) string {
	credWhere := `WHERE false_positive=0`
	triedWhere := ``
	if scoped {
		credWhere = `WHERE false_positive=0 AND domain=? AND username=?`
		triedWhere = `WHERE domain=? AND username=?`
	}
	return `INSERT INTO email_status
	(domain, username, email, status, source, method, password, ip, campaign_id, last_seen, updated_at)
WITH src AS (
	SELECT IFNULL(domain,'') AS domain, IFNULL(username,'') AS username,
	       IFNULL(password,'') AS password, IFNULL(ip,'') AS ip,
	       '` + StatusValid + `' AS status, '' AS method, campaign_id, created_at, 1 AS is_cred
	FROM credentials ` + credWhere + `
	UNION ALL
	SELECT IFNULL(domain,''), IFNULL(username,''), IFNULL(password,''), IFNULL(ip,''),
	       status, IFNULL(method,''), campaign_id, created_at, 0
	FROM tried_logins ` + triedWhere + `
),
ranked AS (
	SELECT domain, username, password, ip, status, method, campaign_id, created_at, is_cred,
		CASE
			WHEN is_cred=1 THEN 1
			WHEN password<>'' AND status IN ('` + StatusUserExist + `','` + StatusInvalid + `','` + StatusLocked + `','` + StatusValid + `','` + StatusMFAUnconfirmed + `') THEN 2
			WHEN password<>'' AND status='` + StatusUserNotExist + `' THEN 3
			WHEN password='' AND status IN ('` + StatusUserExist + `','` + StatusInvalid + `','` + StatusLocked + `','` + StatusValid + `','` + StatusMFAUnconfirmed + `') THEN 4
			WHEN password='' AND status='` + StatusUserNotExist + `' THEN 5
			ELSE 6
		END AS tier
	FROM src
),
winner AS (
	SELECT domain, username, password, ip, method, campaign_id, created_at, tier,
		ROW_NUMBER() OVER (
			PARTITION BY domain, username
			ORDER BY tier ASC, created_at DESC, is_cred DESC
		) AS rn
	FROM ranked
)
SELECT domain, username,
	CASE WHEN domain<>'' THEN username || '@' || domain ELSE username END,
	CASE tier WHEN 1 THEN '` + StatusValid + `'
	          WHEN 2 THEN '` + StatusUserExist + `' WHEN 3 THEN '` + StatusUserNotExist + `'
	          WHEN 4 THEN '` + StatusUserExist + `' WHEN 5 THEN '` + StatusUserNotExist + `'
	          ELSE '` + StatusUnknown + `' END,
	CASE tier WHEN 1 THEN '` + SourceCredential + `'
	          WHEN 2 THEN '` + SourceSpray + `' WHEN 3 THEN '` + SourceSpray + `'
	          WHEN 4 THEN '` + SourceEnum + `' WHEN 5 THEN '` + SourceEnum + `'
	          ELSE '' END,
	method,
	CASE WHEN tier=1 THEN password ELSE '' END,
	ip, campaign_id, created_at, ?
FROM winner WHERE rn=1`
}

var (
	reconcileAllSQL  = reconcileInsertSQL(false)
	reconcileUserSQL = reconcileInsertSQL(true)
)

// ReconcileEmailStatus fully rebuilds the derived email_status roster from
// credentials + tried_logins, applying the precedence documented at the top of
// this file, and returns the number of e-mails written. Safe to call
// repeatedly. Reconciles are serialised so two full rebuilds never run (and
// allocate) at the same time. Use ReconcileEmailStatusForUser after a change
// that touches a single e-mail (e.g. a false-positive toggle) — a full rebuild
// scans the whole table and took ~13s on large tenants.
func (s *Store) ReconcileEmailStatus() (int, error) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`DELETE FROM email_status`); err != nil {
		tx.Rollback()
		return 0, err
	}
	res, err := tx.Exec(reconcileAllSQL, time.Now().Unix())
	if err != nil {
		tx.Rollback()
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ReconcileEmailStatusForUser re-derives ONLY the row for one username@domain,
// leaving every other e-mail untouched. Use it after a change that can affect a
// single e-mail (a false-positive flip, one MFA-check verdict); it is O(rows for
// that user) instead of O(whole table).
func (s *Store) ReconcileEmailStatusForUser(domain, username string) error {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM email_status WHERE domain=? AND username=?`,
		domain, username); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.Exec(reconcileUserSQL, domain, username, domain, username, time.Now().Unix()); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// EmailStatusFilter narrows a reconciled e-mail listing.
type EmailStatusFilter struct {
	CampaignID int64
	Status     string   // exact status match (single)
	Statuses   []string // status set (IN)
	Search     string   // matches email or ip (substring)
	OnlyValid  bool     // only e-mails with a found credential
	Limit      int
	Offset     int
}

// ListEmailStatus returns reconciled per-e-mail rows, newest determining row
// first (Valid credentials surfaced ahead of the rest).
func (s *Store) ListEmailStatus(f EmailStatusFilter) ([]*EmailStatus, error) {
	q := `SELECT id, domain, username, email, status, source, method, password, ip,
		campaign_id, last_seen, updated_at FROM email_status WHERE 1=1`
	var args []any
	if f.CampaignID != 0 {
		q += ` AND campaign_id=?`
		args = append(args, f.CampaignID)
	}
	if f.OnlyValid {
		q += ` AND status=?`
		args = append(args, StatusValid)
	}
	if f.Status != "" {
		q += ` AND status=?`
		args = append(args, f.Status)
	}
	if len(f.Statuses) > 0 {
		q += ` AND status IN (` + placeholders(len(f.Statuses)) + `)`
		for _, st := range f.Statuses {
			args = append(args, st)
		}
	}
	if f.Search != "" {
		like := "%" + f.Search + "%"
		q += ` AND (email LIKE ? OR ip LIKE ?)`
		args = append(args, like, like)
	}
	// Valid first, then most-recent signal.
	q += ` ORDER BY (status='` + StatusValid + `') DESC, last_seen DESC, id DESC`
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
	var out []*EmailStatus
	for rows.Next() {
		var es EmailStatus
		var lastSeen, updatedAt int64
		var source, method, pw, ip sql.NullString
		if err := rows.Scan(&es.ID, &es.Domain, &es.Username, &es.Email, &es.Status,
			&source, &method, &pw, &ip, &es.CampaignID, &lastSeen, &updatedAt); err != nil {
			return nil, err
		}
		es.Source, es.Method, es.Password, es.IP = source.String, method.String, pw.String, ip.String
		es.LastSeen = time.Unix(lastSeen, 0)
		es.UpdatedAt = time.Unix(updatedAt, 0)
		out = append(out, &es)
	}
	return out, rows.Err()
}
