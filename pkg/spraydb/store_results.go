package spraydb

import (
	"database/sql"
	"strings"
	"time"
)

// Status strings produced by the sprayer / enum that the dedup rules key on.
const (
	StatusUserExist    = "User exists"
	StatusUserNotExist = "User does not exist"
	StatusInvalid      = "Invalid email or password"
	StatusLocked       = "Account appears to be locked."
	StatusValid        = "Valid credential"
	// StatusMFAUnconfirmed marks an attempt that came back valid (AADSTS50076, MFA
	// required) but could not be trusted as the account's password because the same
	// user returned valid for several passwords (an MFA-first tenant answers every
	// password the same way). MUST equal sprayer.mfaUnconfirmedStatus.
	StatusMFAUnconfirmed = "MFA (unconfirmed)"
	// StatusUnknown is the reconciled verdict for an e-mail that was seen but
	// never produced a conclusive exists / does-not-exist / valid signal.
	StatusUnknown = "unknown"
)

// Signal source that determined a reconciled EmailStatus (see
// ReconcileEmailStatus). Credential > Spray > Enum in precedence.
const (
	SourceCredential = "credential"
	SourceSpray      = "spray"
	SourceEnum       = "enum"
)

// Skip-reason strings returned by ShouldSkipCombo, so callers (e.g. the campaign
// verify handler) can tally skips per reason without re-deriving the strings.
const (
	SkipReasonInvalidEmail = "invalid email"
	SkipReasonFound        = "credential already found"
	SkipReasonTried        = "already tried"
	SkipReasonGate         = "password-per-user gate"
	// SkipReasonLocked drops a whole user whose most recent attempt within the
	// anti-lockout window came back locked (see ShouldSkipCombo).
	SkipReasonLocked = "account appears locked"
)

// HasEnumVerdict reports whether an e-mail already has a user-enumeration verdict
// (exists or does not exist) from a prior run with the SAME method, so it can be
// skipped when enumerating again. The method scoping lets the same user be
// re-enumerated with a different technique (onedrive|teams_photo|seamless_sso).
// email is "user@domain"; method should be the normalized enum method the
// verdict is being matched against (callers use sprayer.NormalizeEnumMethod).
func (s *Store) HasEnumVerdict(email, method string) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndexByte(email, '@')
	if at <= 0 {
		return false, nil
	}
	username, domain := email[:at], email[at+1:]
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM tried_logins
		WHERE domain=? AND username=? AND method=? AND status IN (?,?) LIMIT 1`,
		domain, username, method, StatusUserExist, StatusUserNotExist).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// InsertCredential stores a found credential, de-duplicated on
// (campaign, domain, username, password, ip). NULLs are normalised to ” so the
// unique index actually dedups.
func (s *Store) InsertCredential(c *Credential) error {
	_, _, err := s.InsertCredentialReturning(c)
	return err
}

// InsertCredentialReturning stores a found credential like InsertCredential and
// additionally reports its row id and whether this call actually inserted it
// (false when the unique index deduplicated an existing row). The orchestrator
// uses this to fire the automatic MFA check only for genuinely new credentials.
func (s *Store) InsertCredentialReturning(c *Credential) (id int64, inserted bool, err error) {
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now()
	}
	res, err := s.db.Exec(`INSERT OR IGNORE INTO credentials
		(created_at, campaign_id, domain, username, password, ip, is_tor, instance_id, log)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		c.CreatedAt.Unix(), c.CampaignID, c.Domain, c.Username, c.Password, c.IP, b2i(c.IsTor), c.InstanceID, c.Log)
	if err != nil {
		return 0, false, err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		id, _ = res.LastInsertId()
		return id, true, nil
	}
	// Deduplicated: look up the existing row id so callers can reference it.
	err = s.db.QueryRow(`SELECT id FROM credentials
		WHERE campaign_id=? AND IFNULL(domain,'')=? AND IFNULL(username,'')=? AND IFNULL(password,'')=? AND IFNULL(ip,'')=?`,
		c.CampaignID, c.Domain, c.Username, c.Password, c.IP).Scan(&id)
	return id, false, err
}

// InsertTriedLogin stores an attempt/enum verdict, de-duplicated the same way.
func (s *Store) InsertTriedLogin(t *TriedLogin) error {
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now()
	}
	if t.Status == "" {
		t.Status = "unknown"
	}
	_, err := s.db.Exec(`INSERT OR IGNORE INTO tried_logins
		(created_at, campaign_id, domain, username, password, ip, status, method)
		VALUES (?,?,?,?,?,?,?,?)`,
		t.CreatedAt.Unix(), t.CampaignID, t.Domain, t.Username, t.Password, t.IP, t.Status, t.Method)
	return err
}

// ShouldSkipCombo decides whether a (email, password) spray/credential-stuffing
// attempt should be skipped. It skips when the user already has a credential (we
// own them — no point spraying more passwords) or when this exact (user, password)
// combo was already tried (a lockout does not count — those get retried). It does
// NOT consult user-enumeration verdicts, which are password-less and per-method
// and must never gate a spray. The anti-lockout gate below is a separate safety
// throttle, not a dedup, and only applies when explicitly configured.
func (s *Store) ShouldSkipCombo(email, password string) (bool, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.IndexByte(email, '@')
	if at <= 0 {
		return true, SkipReasonInvalidEmail, nil
	}
	username, domain := email[:at], email[at+1:]

	// 1) credential already found for this user in the last 30 days — skip the
	//    whole user (we already own the account). Credentials flagged as false
	//    positives don't count: the user should be sprayed again.
	cutoff := time.Now().Add(-30 * 24 * time.Hour).Unix()
	var pw sql.NullString
	if err := s.db.QueryRow(`SELECT password FROM credentials
		WHERE domain=? AND username=? AND created_at>=? AND false_positive=0 LIMIT 1`,
		domain, username, cutoff).Scan(&pw); err == nil {
		return true, SkipReasonFound, nil
	} else if err != sql.ErrNoRows {
		return false, "", err
	}

	// 2) anti-lockout: if the user's MOST RECENT attempt within the window came
	//    back locked, pull the whole user from the spray (every password) until
	//    that window passes — hammering a locked account only prolongs the lock.
	//    Keyed on the latest attempt only, so a newer non-locked verdict (a later
	//    retry that went through) re-enables the user. Uses the anti-lockout
	//    window; independent of the password-per-user limit.
	if _, window := s.gateSnapshot(); window > 0 {
		since := time.Now().Add(-window).Unix()
		var lastStatus string
		err := s.db.QueryRow(`SELECT status FROM tried_logins
			WHERE domain=? AND username=? AND created_at>=?
			ORDER BY created_at DESC, id DESC LIMIT 1`,
			domain, username, since).Scan(&lastStatus)
		if err == nil {
			if lastStatus == StatusLocked {
				return true, SkipReasonLocked, nil
			}
		} else if err != sql.ErrNoRows {
			return false, "", err
		}
	}

	// 3) exact combo already tried (lockouts don't count — they get retried).
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM tried_logins
		WHERE domain=? AND username=? AND password=? AND status<>? LIMIT 1`,
		domain, username, password, StatusLocked).Scan(&one)
	if err == nil {
		return true, SkipReasonTried, nil
	} else if err != sql.ErrNoRows {
		return false, "", err
	}

	// anti-lockout gate: at most N distinct passwords per user within the
	//    window. If the user already hit the cap with OTHER passwords in the
	//    window, skip this new one to avoid triggering a lockout.
	if limit, window := s.gateSnapshot(); limit > 0 {
		since := time.Now().Add(-window).Unix()
		var distinct int
		if err := s.db.QueryRow(`SELECT COUNT(DISTINCT password) FROM tried_logins
			WHERE domain=? AND username=? AND created_at>=? AND password IS NOT NULL AND password<>''`,
			domain, username, since).Scan(&distinct); err != nil {
			return false, "", err
		}
		if distinct >= limit {
			// Allowed only if this exact password is already within the window
			// (counted above); a brand-new password is gated.
			var seen int
			err := s.db.QueryRow(`SELECT 1 FROM tried_logins
				WHERE domain=? AND username=? AND password=? AND created_at>=? LIMIT 1`,
				domain, username, password, since).Scan(&seen)
			if err == sql.ErrNoRows {
				return true, SkipReasonGate, nil
			} else if err != nil {
				return false, "", err
			}
		}
	}

	return false, "", nil
}

// ListCredentials returns found credentials for a campaign (0 = all).
func (s *Store) ListCredentials(campaignID int64) ([]*Credential, error) {
	return s.ListCredentialsSearch(campaignID, "")
}

// ListCredentialsSearch is ListCredentials with an optional free-text filter,
// matched (case-insensitively, as a substring) against the username, domain, full
// email, password, IP, the spray console log and the MFA-check console log.
func (s *Store) ListCredentialsSearch(campaignID int64, search string) ([]*Credential, error) {
	q := `SELECT id, created_at, campaign_id, domain, username, password, ip, is_tor, instance_id, log, false_positive, bypass_mfa FROM credentials`
	var args []any
	var where []string
	if campaignID != 0 {
		where = append(where, `campaign_id=?`)
		args = append(args, campaignID)
	}
	if term := strings.TrimSpace(search); term != "" {
		like := "%" + term + "%"
		where = append(where, `(
			username LIKE ?
			OR COALESCE(domain,'') LIKE ?
			OR (username || '@' || COALESCE(domain,'')) LIKE ?
			OR COALESCE(password,'') LIKE ?
			OR COALESCE(ip,'') LIKE ?
			OR COALESCE(log,'') LIKE ?
			OR EXISTS (SELECT 1 FROM job_logs jl
				WHERE jl.instance_id = credentials.instance_id
				AND credentials.instance_id<>'' AND jl.chunk LIKE ?)
			OR EXISTS (SELECT 1 FROM job_logs jl
				JOIN mfa_checks mc ON mc.instance_id = jl.instance_id
				WHERE mc.credential_id = credentials.id AND jl.chunk LIKE ?)
		)`)
		for i := 0; i < 8; i++ {
			args = append(args, like)
		}
	}
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, " AND ")
	}
	q += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Credential
	for rows.Next() {
		var c Credential
		var created int64
		var isTor, falsePos, bypassMFA int
		var dom, usr, pwd, ip, inst, logTxt sql.NullString
		if err := rows.Scan(&c.ID, &created, &c.CampaignID, &dom, &usr, &pwd, &ip, &isTor, &inst, &logTxt, &falsePos, &bypassMFA); err != nil {
			return nil, err
		}
		c.CreatedAt = time.Unix(created, 0)
		c.Domain, c.Username, c.Password, c.IP = dom.String, usr.String, pwd.String, ip.String
		c.IsTor, c.InstanceID, c.Log = isTor != 0, inst.String, logTxt.String
		c.FalsePositive = falsePos != 0
		c.BypassMFA = bypassMFA != 0
		out = append(out, &c)
	}
	return out, rows.Err()
}

// SetCredentialFalsePositive flags (or unflags) a found credential as a false
// positive. Flagged credentials are kept but excluded from the valid-credentials
// export, from the "user already owned" spray skip and from email-status
// reconciliation (callers should reconcile afterwards to refresh the roster).
func (s *Store) SetCredentialFalsePositive(id int64, fp bool) error {
	_, err := s.db.Exec(`UPDATE credentials SET false_positive=? WHERE id=?`, b2i(fp), id)
	return err
}

// TriedFilter narrows a tried-logins listing (password-attempt tracking).
type TriedFilter struct {
	CampaignID  int64
	Status      string   // exact status match (single)
	Statuses    []string // status set (IN); used by the enum/spray tabs
	Search      string   // matches username, password or ip (substring)
	HasPassword bool     // only rows with a non-empty password (the spray tab)
	OnlyValid   bool     // only users a credential was obtained for (EXISTS in credentials)
	Limit       int
	Offset      int
}

// ListTriedLogins returns password attempts newest first: username (email),
// password, date/time, status and external IP — for the attempt-tracking UI.
func (s *Store) ListTriedLogins(f TriedFilter) ([]*TriedLogin, error) {
	q := `SELECT id, created_at, campaign_id, domain, username, password, ip, status, method
		FROM tried_logins WHERE 1=1`
	var args []any
	if f.CampaignID != 0 {
		q += ` AND campaign_id=?`
		args = append(args, f.CampaignID)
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
	if f.HasPassword {
		q += ` AND password IS NOT NULL AND password <> ''`
	}
	if f.OnlyValid {
		// Only users for whom a credential was obtained (matched by domain+username).
		q += ` AND EXISTS (SELECT 1 FROM credentials c
			WHERE c.username = tried_logins.username
			  AND IFNULL(c.domain,'') = IFNULL(tried_logins.domain,''))`
	}
	if f.Search != "" {
		like := "%" + f.Search + "%"
		q += ` AND (username LIKE ? OR password LIKE ? OR ip LIKE ? OR domain LIKE ?)`
		args = append(args, like, like, like, like)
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
	var out []*TriedLogin
	for rows.Next() {
		var tl TriedLogin
		var created int64
		var dom, usr, pwd, ip, status, method sql.NullString
		if err := rows.Scan(&tl.ID, &created, &tl.CampaignID, &dom, &usr, &pwd, &ip, &status, &method); err != nil {
			return nil, err
		}
		tl.CreatedAt = time.Unix(created, 0)
		tl.Domain, tl.Username, tl.Password, tl.IP, tl.Status = dom.String, usr.String, pwd.String, ip.String, status.String
		tl.Method = method.String
		out = append(out, &tl)
	}
	return out, rows.Err()
}

// UpsertTenantInfo stores/updates the recon result for a domain (keyed by domain).
func (s *Store) UpsertTenantInfo(t *TenantInfo) error {
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now()
	}
	_, err := s.db.Exec(`INSERT INTO tenant_info
		(created_at, campaign_id, domain, tenant_name, tenant_id, namespace_type,
		 auth_url, sts, related_domains, brand, mdi, sharepoint_url, spf, raw)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(domain) DO UPDATE SET
		 created_at=excluded.created_at, campaign_id=excluded.campaign_id,
		 tenant_name=excluded.tenant_name, tenant_id=excluded.tenant_id,
		 namespace_type=excluded.namespace_type, auth_url=excluded.auth_url,
		 sts=excluded.sts, related_domains=excluded.related_domains,
		 brand=excluded.brand, mdi=excluded.mdi,
		 sharepoint_url=excluded.sharepoint_url, spf=excluded.spf, raw=excluded.raw`,
		t.CreatedAt.Unix(), t.CampaignID, t.Domain, t.TenantName, t.TenantID,
		t.NamespaceType, t.AuthURL, t.STS, t.RelatedDomains, t.Brand, t.MDI,
		t.SharepointURL, t.SPF, t.Raw)
	return err
}

// ListTenantInfo returns stored O365 tenant recon results newest first.
func (s *Store) ListTenantInfo() ([]*TenantInfo, error) {
	rows, err := s.db.Query(`SELECT id, created_at, campaign_id, domain, tenant_name,
		tenant_id, namespace_type, auth_url, sts, related_domains, brand, mdi,
		sharepoint_url, spf, raw
		FROM tenant_info ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*TenantInfo
	for rows.Next() {
		var t TenantInfo
		var created int64
		var name, tid, ns, auth, sts, rel, brand, mdi, sp, spf, raw sql.NullString
		if err := rows.Scan(&t.ID, &created, &t.CampaignID, &t.Domain, &name, &tid, &ns,
			&auth, &sts, &rel, &brand, &mdi, &sp, &spf, &raw); err != nil {
			return nil, err
		}
		t.CreatedAt = time.Unix(created, 0)
		t.TenantName, t.TenantID, t.NamespaceType = name.String, tid.String, ns.String
		t.AuthURL, t.STS, t.RelatedDomains = auth.String, sts.String, rel.String
		t.Brand, t.MDI = brand.String, mdi.String
		t.SharepointURL, t.SPF, t.Raw = sp.String, spf.String, raw.String
		out = append(out, &t)
	}
	return out, rows.Err()
}

// Utilization is a source-IP usage window (o365spray's "utilization" report).
type Utilization struct {
	SrcIP string
	First time.Time
	Last  time.Time
	IsTor bool // any job via this IP went through Tor
}

// Utilization reports, per source IP, the first start and last end across jobs,
// and whether the IP was a Tor exit (any job through it flagged is_tor_ip).
func (s *Store) Utilization(campaignID int64) ([]Utilization, error) {
	q := `SELECT src_ip, MIN(started_at), COALESCE(MAX(ended_at), MAX(started_at)), MAX(is_tor_ip)
		FROM jobs WHERE src_ip IS NOT NULL AND src_ip <> ''`
	var args []any
	if campaignID != 0 {
		q += ` AND campaign_id=?`
		args = append(args, campaignID)
	}
	q += ` GROUP BY src_ip ORDER BY 2`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Utilization
	for rows.Next() {
		var u Utilization
		var first, last, isTor sql.NullInt64
		if err := rows.Scan(&u.SrcIP, &first, &last, &isTor); err != nil {
			return nil, err
		}
		if first.Valid {
			u.First = time.Unix(first.Int64, 0)
		}
		if last.Valid {
			u.Last = time.Unix(last.Int64, 0)
		}
		u.IsTor = isTor.Valid && isTor.Int64 != 0
		out = append(out, u)
	}
	return out, rows.Err()
}
