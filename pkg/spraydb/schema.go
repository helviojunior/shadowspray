package spraydb

import (
	"database/sql"
	"os"
	"sync"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite (no cgo: keeps cross-compiling simple)
)

// schema is the full ShadowSpray control/results DDL. Idempotent
// (CREATE ... IF NOT EXISTS), applied on Open. Timestamps are Unix epoch
// seconds (INTEGER), consistent with the sessions table.
const schema = `
CREATE TABLE IF NOT EXISTS clients (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	guid       TEXT    NOT NULL UNIQUE,
	name       TEXT    NOT NULL,
	domains    TEXT,
	created_at INTEGER NOT NULL,
	-- mfa_legacy_authoritative: per-client MFA-check verdict policy. When 1, the
	-- O365 gap-matrix trusts the legacy protocols over the OAuth signal for
	-- credential validity (this tenant's AADSTS50076 is a false positive), but
	-- only when no token was issued during the test.
	mfa_legacy_authoritative INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS campaigns (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	guid        TEXT    NOT NULL UNIQUE,
	client_id   INTEGER NOT NULL DEFAULT 0,
	name        TEXT    NOT NULL,
	mode        TEXT    NOT NULL DEFAULT 'spray',
	domain      TEXT,
	sprayer     TEXT    NOT NULL DEFAULT 'trevorspray',
	method      TEXT,
	profile     TEXT    NOT NULL DEFAULT 'full',
	pool_id     INTEGER NOT NULL DEFAULT 0,
	status      TEXT    NOT NULL DEFAULT 'draft',
	line_fmt    TEXT    NOT NULL DEFAULT '{email}:{password}',
	min_lines   INTEGER NOT NULL DEFAULT 40,
	max_lines   INTEGER NOT NULL DEFAULT 60,
	max_tries   INTEGER NOT NULL DEFAULT 5,
	total_jobs  INTEGER NOT NULL DEFAULT 0,
	created_by  TEXT,
	notes       TEXT,
	created_at  INTEGER NOT NULL,
	started_at  INTEGER,
	ended_at    INTEGER,
	deleted_at  INTEGER
);
CREATE INDEX IF NOT EXISTS idx_campaigns_status ON campaigns(status);

CREATE TABLE IF NOT EXISTS jobs (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	campaign_id  INTEGER NOT NULL,
	idx          INTEGER NOT NULL,
	target_file  TEXT    NOT NULL,
	content      TEXT    NOT NULL DEFAULT '',
	status       TEXT    NOT NULL DEFAULT 'pending',
	attempt      INTEGER NOT NULL DEFAULT 0,
	host_id      INTEGER NOT NULL DEFAULT 0,
	instance_id  TEXT,
	src_ip       TEXT,
	is_tor_ip    INTEGER NOT NULL DEFAULT 0,
	error        TEXT,
	summary      TEXT,
	created_at   INTEGER NOT NULL,
	started_at   INTEGER,
	ended_at     INTEGER,
	heartbeat_at INTEGER,
	UNIQUE(campaign_id, idx)
);
CREATE INDEX IF NOT EXISTS idx_jobs_status   ON jobs(status);
CREATE INDEX IF NOT EXISTS idx_jobs_campaign ON jobs(campaign_id, status);

CREATE TABLE IF NOT EXISTS credentials (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at  INTEGER NOT NULL,
	campaign_id INTEGER NOT NULL DEFAULT 0,
	domain      TEXT,
	username    TEXT,
	password    TEXT,
	ip          TEXT,
	is_tor      INTEGER NOT NULL DEFAULT 0,
	instance_id TEXT,
	log         TEXT,
	false_positive INTEGER NOT NULL DEFAULT 0,
	bypass_mfa     INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS creds_idx
	ON credentials(campaign_id, domain, username, password, ip);
CREATE INDEX IF NOT EXISTS idx_credentials_lookup
	ON credentials(domain, username, created_at);

-- mfa_checks: one O365 MFA-gap-matrix run per credential (manual "Check MFA" or
-- the automatic post-credential check). Keeps the run's status, the Docker
-- instance that produced the console log, and the parsed verdict. The headline
-- verdict (false_positive / bypass_mfa) is also written back onto the credential
-- row; this table keeps the history and the raw JSON report.
CREATE TABLE IF NOT EXISTS mfa_checks (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	credential_id  INTEGER NOT NULL,
	campaign_id    INTEGER NOT NULL DEFAULT 0,
	status         TEXT    NOT NULL DEFAULT 'pending',
	instance_id    TEXT,
	credential_valid INTEGER NOT NULL DEFAULT 0,
	false_positive INTEGER NOT NULL DEFAULT 0,
	bypass_mfa     INTEGER NOT NULL DEFAULT 0,
	result         TEXT,
	error          TEXT,
	created_at     INTEGER NOT NULL,
	started_at     INTEGER,
	ended_at       INTEGER
);
CREATE INDEX IF NOT EXISTS idx_mfa_checks_cred ON mfa_checks(credential_id, id DESC);

CREATE TABLE IF NOT EXISTS tried_logins (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at  INTEGER NOT NULL,
	campaign_id INTEGER NOT NULL DEFAULT 0,
	domain      TEXT,
	username    TEXT,
	password    TEXT,
	ip          TEXT,
	status      TEXT    NOT NULL DEFAULT 'unknown',
	-- user-enum technique that produced this verdict (onedrive|teams_photo|
	-- seamless_sso); empty for password-spray attempts. Lets the "already tested"
	-- check be per-method, so a user can be re-enumerated with a different method.
	method      TEXT    NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS tried_idx
	ON tried_logins(campaign_id, domain, username, password, ip);
CREATE INDEX IF NOT EXISTS idx_tried_logins_lookup
	ON tried_logins(domain, username, password, status);

-- Reconciled per-e-mail roster: the single authoritative LAST status of every
-- e-mail seen across user-enumeration, password-spray and credential-stuffing.
-- It is a DERIVED table, fully rebuilt by ReconcileEmailStatus at the end of
-- each campaign run and on demand (the "Data reconciliation" button). Precedence
-- when resolving one e-mail: a found credential (Valid) is final and overrides
-- everything; otherwise a password-spray / credential-stuffing verdict overrides
-- the user-enumeration verdict (spray has priority on exists/does-not-exist).
CREATE TABLE IF NOT EXISTS email_status (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	domain      TEXT    NOT NULL DEFAULT '',
	username    TEXT    NOT NULL DEFAULT '',
	email       TEXT    NOT NULL,
	status      TEXT    NOT NULL,            -- Valid credential | User exists | User does not exist | unknown
	source      TEXT    NOT NULL DEFAULT '', -- credential | spray | enum
	method      TEXT    NOT NULL DEFAULT '', -- user-enum technique when source=enum
	password    TEXT,                        -- password of the found credential (source=credential)
	ip          TEXT,                        -- external IP of the determining attempt
	campaign_id INTEGER NOT NULL DEFAULT 0,  -- campaign of the determining attempt
	last_seen   INTEGER NOT NULL,            -- created_at of the determining row
	updated_at  INTEGER NOT NULL,            -- when reconciliation wrote this row
	UNIQUE(domain, username)
);
CREATE INDEX IF NOT EXISTS idx_email_status_status ON email_status(status);

CREATE TABLE IF NOT EXISTS tenant_info (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at      INTEGER NOT NULL,
	campaign_id     INTEGER NOT NULL DEFAULT 0,
	domain          TEXT    NOT NULL UNIQUE,
	tenant_name     TEXT,
	tenant_id       TEXT,
	namespace_type  TEXT,
	auth_url        TEXT,
	sts             TEXT,
	related_domains TEXT,
	brand           TEXT,
	mdi             TEXT,
	sharepoint_url  TEXT,
	spf             TEXT,
	raw             TEXT
);

CREATE TABLE IF NOT EXISTS docker_hosts (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	guid        TEXT    NOT NULL UNIQUE,
	name        TEXT    NOT NULL,
	kind        TEXT    NOT NULL DEFAULT 'local',
	endpoint    TEXT    NOT NULL,
	tls_ca      TEXT,
	tls_cert    TEXT,
	tls_key     TEXT,
	enabled     INTEGER NOT NULL DEFAULT 1,
	status      TEXT    NOT NULL DEFAULT 'unknown',
	version     TEXT,
	image_ready INTEGER NOT NULL DEFAULT 0,
	last_check  INTEGER,
	created_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS spray_pools (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	guid          TEXT    NOT NULL UNIQUE,
	name          TEXT    NOT NULL,
	simultaneous  INTEGER NOT NULL DEFAULT 3,
	delay_min_ms  INTEGER NOT NULL DEFAULT 100,
	delay_max_ms  INTEGER NOT NULL DEFAULT 500,
	use_tor       INTEGER NOT NULL DEFAULT 1,
	proxy         TEXT,
	include_hosts TEXT,
	exclude_hosts TEXT,
	spray_min_lines INTEGER NOT NULL DEFAULT 50,
	spray_max_lines INTEGER NOT NULL DEFAULT 50,
	enum_min_lines  INTEGER NOT NULL DEFAULT 50,
	enum_max_lines  INTEGER NOT NULL DEFAULT 50,
	created_at    INTEGER NOT NULL
);

-- Console/screen output of each Docker execution, appended as it streams
-- (Jenkins-console style). Viewable per job (job_id) or globally across all
-- running containers (ordered by id). instance_id lets the global view label
-- each line with the Docker instance that produced it.
CREATE TABLE IF NOT EXISTS job_logs (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	job_id      INTEGER NOT NULL,
	campaign_id INTEGER NOT NULL DEFAULT 0,
	instance_id TEXT,
	created_at  INTEGER NOT NULL,
	stream      TEXT,
	chunk       TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_job_logs_job ON job_logs(job_id, id);

CREATE TABLE IF NOT EXISTS app_settings (
	key        TEXT PRIMARY KEY,
	value      TEXT,
	updated_at INTEGER NOT NULL
);

-- Named wordlists (users/passwords). The file lives under the data dir;
-- this table keeps the metadata and the line count.
CREATE TABLE IF NOT EXISTS wordlists (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	guid       TEXT    NOT NULL UNIQUE,
	name       TEXT    NOT NULL,
	kind       TEXT    NOT NULL DEFAULT 'users',
	source     TEXT    NOT NULL DEFAULT 'upload',
	url        TEXT,
	filename   TEXT    NOT NULL,
	lines      INTEGER NOT NULL DEFAULT 0,
	size       INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

-- Outbound webhooks fired when a credential is found. recipients and headers
-- are JSON; headers may carry a per-header "secret" flag (masked in the UI).
CREATE TABLE IF NOT EXISTS webhooks (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	guid          TEXT    NOT NULL UNIQUE,
	name          TEXT    NOT NULL,
	enabled       INTEGER NOT NULL DEFAULT 1,
	event         TEXT    NOT NULL DEFAULT 'credential_found',
	url           TEXT    NOT NULL,
	method        TEXT    NOT NULL DEFAULT 'POST',
	content_type  TEXT    NOT NULL DEFAULT 'application/json',
	body_template TEXT,
	recipients    TEXT,
	headers       TEXT,
	created_at    INTEGER NOT NULL
);

-- Outbound HTTP audit trail. Rows are captured INSIDE the sprayer container by a
-- requests/httpx shim into a per-container SQLite, then merged here on job sync.
-- instance_id ties every row to the ephemeral Docker instance that made it, so
-- the audit UI can filter/separate by instance. Secrets arrive pre-masked.
CREATE TABLE IF NOT EXISTS external_calls (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at   INTEGER NOT NULL,
	instance_id  TEXT,
	host_id      INTEGER NOT NULL DEFAULT 0,
	campaign_id  INTEGER NOT NULL DEFAULT 0,
	job_id       INTEGER NOT NULL DEFAULT 0,
	provider     TEXT,
	context      TEXT,
	method       TEXT,
	url          TEXT,
	remote_ip    TEXT,
	status_code  INTEGER,
	duration_ms  INTEGER,
	req_headers  TEXT,
	req_payload  TEXT,
	resp_payload TEXT,
	error        TEXT,
	-- stable per-row fingerprint from the container, so repeated syncs are idempotent
	src_rowid    TEXT,
	UNIQUE(instance_id, src_rowid)
);
CREATE INDEX IF NOT EXISTS idx_extcall_created  ON external_calls(created_at);
CREATE INDEX IF NOT EXISTS idx_extcall_instance ON external_calls(instance_id, created_at);
CREATE INDEX IF NOT EXISTS idx_extcall_job      ON external_calls(job_id);

-- Performance indexes for the result/listing screens, which order newest-first
-- and filter by status/campaign. Without these, "Attempts" (tried_logins) and
-- "Credentials" do a full table scan + sort on every load.
--   tried_logins: the Attempts tabs order by created_at DESC and filter by
--   status (enum tab) / campaign; a (sortcol) index lets SQLite walk in order
--   and stop at the LIMIT instead of sorting the whole table.
CREATE INDEX IF NOT EXISTS idx_tried_created          ON tried_logins(created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_tried_status_created   ON tried_logins(status, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_tried_campaign_created ON tried_logins(campaign_id, created_at DESC, id DESC);
--   credentials: the Credentials screen orders by created_at DESC.
CREATE INDEX IF NOT EXISTS idx_credentials_created          ON credentials(created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_credentials_campaign_created ON credentials(campaign_id, created_at DESC, id DESC);
--   jobs: the IP Utilization report groups by src_ip.
CREATE INDEX IF NOT EXISTS idx_jobs_src_ip ON jobs(src_ip);
`

// Store is the SQLite-backed ShadowSpray data store.
type Store struct {
	db *sql.DB

	// gate is the anti-lockout throttle: at most Limit distinct passwords per
	// user within Window (0 = disabled). Loaded from settings; read on every
	// ShouldSkipCombo.
	gateMu sync.RWMutex
	gate   gateConfig

	// reconcileMu serialises ReconcileEmailStatus so two full rebuilds never run
	// (and allocate the big window sort) at the same time.
	reconcileMu sync.Mutex
}

type gateConfig struct {
	limit  int
	window time.Duration
}

// Open opens (or creates) the ShadowSpray database at path (mode 0600) and
// applies the schema. It shares the file with the sessions/auth stores; WAL
// keeps concurrent access across the independent connections safe.
func Open(path string) (*Store, error) {
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		f.Close()
	}
	_ = os.Chmod(path, 0o600)
	db, err := sql.Open("sqlite", "file:"+path+
		"?_pragma=busy_timeout(5000)"+
		"&_pragma=journal_mode(WAL)"+
		"&_pragma=synchronous(NORMAL)"+
		"&_pragma=foreign_keys(ON)"+
		"&_pragma=cache_size(-16000)"+ // ~16 MB page cache (negative = KiB)
		"&_pragma=mmap_size(268435456)"+ // 256 MB memory-mapped I/O
		"&_pragma=temp_store(MEMORY)") // keep sort/temp b-trees in RAM
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	migrate(db)
	// Give the query planner statistics so it picks the right index. On the
	// first start with index support there are none (sqlite_stat1 absent), so run
	// a one-time full ANALYZE; afterwards PRAGMA optimize keeps them fresh cheaply.
	var hasStats int
	_ = db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='sqlite_stat1'`).Scan(&hasStats)
	if hasStats == 0 {
		_, _ = db.Exec(`ANALYZE`)
	} else {
		_, _ = db.Exec(`PRAGMA optimize`)
	}
	return &Store{db: db}, nil
}

// migrate applies additive column migrations to pre-existing databases. SQLite
// errors on a duplicate ADD COLUMN, which we ignore (the column already exists).
func migrate(db *sql.DB) {
	for _, stmt := range []string{
		`ALTER TABLE campaigns ADD COLUMN client_id INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE tenant_info ADD COLUMN sharepoint_url TEXT`,
		`ALTER TABLE tenant_info ADD COLUMN spf TEXT`,
		`ALTER TABLE wordlists ADD COLUMN kind TEXT NOT NULL DEFAULT 'users'`,
		`ALTER TABLE spray_pools ADD COLUMN spray_min_lines INTEGER NOT NULL DEFAULT 50`,
		`ALTER TABLE spray_pools ADD COLUMN spray_max_lines INTEGER NOT NULL DEFAULT 50`,
		`ALTER TABLE spray_pools ADD COLUMN enum_min_lines INTEGER NOT NULL DEFAULT 50`,
		`ALTER TABLE spray_pools ADD COLUMN enum_max_lines INTEGER NOT NULL DEFAULT 50`,
		`ALTER TABLE campaigns ADD COLUMN deleted_at INTEGER`,
		`ALTER TABLE credentials ADD COLUMN log TEXT`,
		`ALTER TABLE credentials ADD COLUMN is_tor INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE credentials ADD COLUMN instance_id TEXT`,
		`ALTER TABLE credentials ADD COLUMN false_positive INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE credentials ADD COLUMN bypass_mfa INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE tried_logins ADD COLUMN method TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE clients ADD COLUMN mfa_legacy_authoritative INTEGER NOT NULL DEFAULT 0`,
		// Performance indexes (added after large tenants hit full scans / huge
		// temp sorts). idx_tried_dom_user_created also removes the in-RAM sort
		// that made ReconcileEmailStatus the app's top OOM risk. IF NOT EXISTS so
		// these are cheap no-ops once built.
		`CREATE INDEX IF NOT EXISTS idx_email_status_campaign ON email_status(campaign_id)`,
		`CREATE INDEX IF NOT EXISTS idx_tried_dom_user_created ON tried_logins(domain, username, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_job_logs_campaign ON job_logs(campaign_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_job_logs_instance ON job_logs(instance_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_extcall_campaign ON external_calls(campaign_id, created_at)`,
	} {
		_, _ = db.Exec(stmt)
	}
}

// DB exposes the underlying handle (for the orchestrator's custom queries).
func (s *Store) DB() *sql.DB { return s.db }

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullUnix(t *time.Time) sql.NullInt64 {
	if t == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: t.Unix(), Valid: true}
}

func fromUnix(n sql.NullInt64) *time.Time {
	if !n.Valid {
		return nil
	}
	t := time.Unix(n.Int64, 0)
	return &t
}
