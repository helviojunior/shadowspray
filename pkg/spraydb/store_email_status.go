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

// existence verdict buckets for a raw status string.
const (
	exNone     = 0
	exExists   = 1
	exNotExist = 2
)

// classifyExistence maps a raw attempt/enum status to an existence verdict.
// Any response that could only come from a real account (wrong password,
// locked, a valid credential) proves existence.
func classifyExistence(status string) int {
	switch status {
	case StatusUserExist, StatusInvalid, StatusLocked, StatusValid, StatusMFAUnconfirmed:
		return exExists
	case StatusUserNotExist:
		return exNotExist
	default:
		return exNone
	}
}

// esCand is the most recent row seen for one (group, tier/verdict) slot.
type esCand struct {
	ok         bool
	password   string
	ip         string
	method     string
	campaignID int64
	createdAt  int64
}

// ReconcileEmailStatus fully rebuilds the email_status table from credentials
// and tried_logins and returns the number of e-mails written. Safe to call
// repeatedly; it is a derived table (DELETE + rebuild in one transaction).
func (s *Store) ReconcileEmailStatus() (int, error) {
	// Scan both sources ordered by e-mail then time ascending, so the LAST write
	// into each slot is the most recent row. credentials has no status column:
	// those rows are tagged is_cred=1 and classified as Valid.
	rows, err := s.db.Query(`
		SELECT IFNULL(domain,''), IFNULL(username,''), IFNULL(password,''), IFNULL(ip,''),
		       '` + StatusValid + `' AS status, '' AS method, campaign_id, created_at, 1 AS is_cred
		FROM credentials
		WHERE false_positive=0
		UNION ALL
		SELECT IFNULL(domain,''), IFNULL(username,''), IFNULL(password,''), IFNULL(ip,''),
		       status, IFNULL(method,''), campaign_id, created_at, 0 AS is_cred
		FROM tried_logins
		ORDER BY 1, 2, 8`)
	if err != nil {
		return 0, err
	}

	var out []EmailStatus
	var (
		curDom, curUser                              string
		have                                         bool
		credC, sprayEx, sprayNo, enumEx, enumNo, any esCand
	)

	flush := func() {
		if !have {
			return
		}
		var (
			status string
			source string
			r      esCand
		)
		switch {
		case credC.ok:
			status, source, r = StatusValid, SourceCredential, credC
		case sprayEx.ok:
			status, source, r = StatusUserExist, SourceSpray, sprayEx
		case sprayNo.ok:
			status, source, r = StatusUserNotExist, SourceSpray, sprayNo
		case enumEx.ok:
			status, source, r = StatusUserExist, SourceEnum, enumEx
		case enumNo.ok:
			status, source, r = StatusUserNotExist, SourceEnum, enumNo
		default:
			status, source, r = StatusUnknown, "", any
		}
		email := curUser
		if curDom != "" {
			email = curUser + "@" + curDom
		}
		es := EmailStatus{
			Domain: curDom, Username: curUser, Email: email,
			Status: status, Source: source, Method: r.method,
			IP: r.ip, CampaignID: r.campaignID,
			LastSeen: time.Unix(r.createdAt, 0),
		}
		if source == SourceCredential {
			es.Password = r.password
		}
		out = append(out, es)
	}

	reset := func(dom, user string) {
		curDom, curUser, have = dom, user, true
		credC, sprayEx, sprayNo, enumEx, enumNo, any = esCand{}, esCand{}, esCand{}, esCand{}, esCand{}, esCand{}
	}

	for rows.Next() {
		var (
			dom, user, pw, ip, status, method string
			campaignID, createdAt             int64
			isCred                            int
		)
		if err := rows.Scan(&dom, &user, &pw, &ip, &status, &method, &campaignID, &createdAt, &isCred); err != nil {
			rows.Close()
			return 0, err
		}
		if !have || dom != curDom || user != curUser {
			flush()
			reset(dom, user)
		}
		c := esCand{ok: true, password: pw, ip: ip, method: method, campaignID: campaignID, createdAt: createdAt}
		any = c
		switch {
		case isCred == 1:
			credC = c
		case pw != "": // password spray / credential stuffing (an actual password was tried)
			switch classifyExistence(status) {
			case exExists:
				sprayEx = c
			case exNotExist:
				sprayNo = c
			}
		default: // user enumeration (a password-less existence verdict, whatever method produced it)
			switch classifyExistence(status) {
			case exExists:
				enumEx = c
			case exNotExist:
				enumNo = c
			}
		}
	}
	flush()
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	// Rebuild the table atomically.
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`DELETE FROM email_status`); err != nil {
		tx.Rollback()
		return 0, err
	}
	stmt, err := tx.Prepare(`INSERT INTO email_status
		(domain, username, email, status, source, method, password, ip, campaign_id, last_seen, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		return 0, err
	}
	now := time.Now().Unix()
	for _, es := range out {
		if _, err := stmt.Exec(es.Domain, es.Username, es.Email, es.Status, es.Source,
			es.Method, es.Password, es.IP, es.CampaignID, es.LastSeen.Unix(), now); err != nil {
			stmt.Close()
			tx.Rollback()
			return 0, err
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(out), nil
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
