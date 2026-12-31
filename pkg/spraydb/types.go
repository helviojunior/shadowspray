// Package spraydb is the ShadowSpray control/results data model, persisted in
// the single SQLite database (shared file with sessions/auth).
//
// It ports the o365spray control schema (spray/credentials/tried_logins) to
// SQLite and adds the orchestration tables that replace the Jenkins pipeline:
// campaigns, jobs, Docker hosts, spray pools, plus O365 tenant recon results.
package spraydb

import "time"

// Campaign mode.
const (
	ModeSpray       = "spray"        // password spraying (users × passwords)
	ModeCredential  = "credential"   // credential stuffing (user:password pairs)
	ModeUserEnum    = "user-enum"    // valid-user enumeration
	ModeTenantRecon = "tenant-recon" // O365 tenant enumeration
)

// AllDomains is the sentinel stored in Campaign.Domain when a campaign targets
// every domain of its client ("Todos os domínios" / "All domains"): each
// username is permuted across all of the client's domains. It is intentionally
// not a valid domain so it never collides with a real one.
const AllDomains = "*"

// Container profile for a job/pool.
const (
	ProfileFull   = "full"          // Tor/proxychains in the container (IP rotation)
	ProfileDirect = "python-direto" // plain Python image, no Tor
)

// Campaign status.
const (
	CampaignDraft     = "draft"
	CampaignPreparing = "preparing"
	CampaignRunning   = "running"
	CampaignPaused    = "paused"
	CampaignCompleted = "completed"
	CampaignFailed    = "failed"
	CampaignCancelled = "cancelled"
)

// Job status (mirrors the shadowindex worker lifecycle).
const (
	JobPending   = "pending"
	JobRunning   = "running"
	JobCompleted = "completed"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

// Docker host kind.
const (
	HostLocal  = "local"
	HostRemote = "remote"
)

// Docker host health.
const (
	HostUnknown     = "unknown"
	HostHealthy     = "healthy"
	HostUnreachable = "unreachable"
)

// Client is an engagement target: a name and one or more domains. Campaigns and
// recon runs belong to a client.
type Client struct {
	ID        int64
	GUID      string
	Name      string
	Domains   []string
	CreatedAt time.Time
	// MFALegacyAuthoritative is the per-client MFA-check verdict policy. When true,
	// the O365 gap-matrix check trusts the legacy protocols (EWS/Autodiscover/
	// ActiveSync/SMTP/IMAP/POP) over the OAuth signal for credential validity (this
	// tenant's AADSTS50076 does not reliably prove a valid password), but only when
	// no token was issued during the test — an issued token is unforgeable proof and
	// always wins.
	MFALegacyAuthoritative bool
}

// Campaign is one spray/enum/recon run (the o365spray "build").
type Campaign struct {
	ID        int64
	GUID      string
	ClientID  int64
	Name      string
	Mode      string // ModeSpray | ModeUserEnum | ModeTenantRecon
	Domain    string
	Sprayer   string // plugin name, e.g. "trevorspray"
	Method    string // sprayer-specific method/module (optional)
	Profile   string // ProfileFull | ProfileDirect
	PoolID    int64  // 0 = none
	Status    string
	LineFmt   string // e.g. "{email}:{password}"
	MinLines  int
	MaxLines  int
	MaxTries  int
	TotalJobs int
	CreatedBy string
	Notes     string
	CreatedAt time.Time
	StartedAt *time.Time
	EndedAt   *time.Time
}

// Job is one unit of work (an o365spray split file), dispatched to a container.
// The spray file content is stored in the DB (Content) so nothing is written to
// the Docker host filesystem: it is streamed into the container via the API.
type Job struct {
	ID          int64
	CampaignID  int64
	Index       int
	TargetFile  string // logical name, e.g. "spray_000001.txt"
	Content     string // email:password lines (empty for recon jobs)
	Status      string
	Attempt     int
	HostID      int64  // assigned Docker host (0 = unassigned)
	InstanceID  string // ephemeral Docker instance UUID that ran this job
	SrcIP       string
	IsTorIP     bool
	Error       string
	Summary     string // JSON counts (valid/tried/existent)
	CreatedAt   time.Time
	StartedAt   *time.Time
	EndedAt     *time.Time
	HeartbeatAt *time.Time
}

// Credential is a valid login found.
type Credential struct {
	ID         int64
	CreatedAt  time.Time
	CampaignID int64
	Domain     string
	Username   string
	Password   string
	IP         string // external/egress IP used when the credential was obtained
	IsTor      bool   // whether that egress IP was a Tor exit
	InstanceID string // Docker instance that produced the hit
	Log        string // console lines mentioning this user (loot/MFA-bypass context)
	// FalsePositive marks a credential the operator reviewed (or the O365 MFA
	// gap-matrix check) judged not to be a real hit. Flagged credentials stay in
	// the table (evidence/log preserved) but are excluded from the valid-
	// credentials export, from the "user already owned" spray skip, and from
	// email-status reconciliation.
	FalsePositive bool
	// BypassMFA marks a credential for which the O365 MFA gap-matrix check found
	// at least one channel that accepted the password without completing MFA
	// (a token issued without MFA, or a legacy protocol that accepted the login).
	BypassMFA bool

	// --- transient (not DB columns): latest MFA check for this credential, filled
	// by FillMFAStatus for the Credentials screen. ---
	MFACheckStatus     string    `json:",omitempty"` // "" | pending | running | completed | failed
	MFACheckInstanceID string    `json:",omitempty"` // Docker instance whose console log holds the run
	MFACheckedAt       time.Time `json:",omitempty"`
	// MFACredentialValid is the latest check's verdict that the password is real
	// (valid signal and not a false positive). Distinguishes a validated credential
	// from an inconclusive check (completed but neither valid nor false positive).
	MFACredentialValid bool `json:",omitempty"`
}

// MFACheckStatus values.
const (
	MFAPending   = "pending"
	MFARunning   = "running"
	MFACompleted = "completed"
	MFAFailed    = "failed"
)

// MFACheck is one O365 MFA-gap-matrix run against a credential.
type MFACheck struct {
	ID              int64
	CredentialID    int64
	CampaignID      int64
	Status          string
	InstanceID      string
	CredentialValid bool
	FalsePositive   bool
	BypassMFA       bool
	Result          string // JSON verdict (token gaps, legacy accepted, preflight code)
	Error           string
	CreatedAt       time.Time
	StartedAt       *time.Time
	EndedAt         *time.Time
}

// TriedLogin is a login attempt (also stores user-enum verdicts).
type TriedLogin struct {
	ID         int64
	CreatedAt  time.Time
	CampaignID int64
	Domain     string
	Username   string
	Password   string
	IP         string
	Status     string
	Method     string // user-enum technique (onedrive|teams_photo|seamless_sso); empty for spray attempts
}

// EmailStatus is the reconciled single authoritative LAST status of one e-mail,
// derived from the credentials and tried_logins tables (see
// ReconcileEmailStatus). One row per distinct username@domain.
type EmailStatus struct {
	ID         int64
	Domain     string
	Username   string
	Email      string
	Status     string // StatusValid | StatusUserExist | StatusUserNotExist | StatusUnknown
	Source     string // SourceCredential | SourceSpray | SourceEnum
	Method     string // user-enum technique when Source == SourceEnum
	Password   string // password of the found credential when Source == SourceCredential
	IP         string
	CampaignID int64
	LastSeen   time.Time
	UpdatedAt  time.Time
}

// TenantInfo is the result of an O365 tenant recon for a domain.
type TenantInfo struct {
	ID             int64
	CreatedAt      time.Time
	CampaignID     int64
	Domain         string
	TenantName     string
	TenantID       string
	NamespaceType  string // Managed | Federated | Unknown
	AuthURL        string
	STS            string
	RelatedDomains string // JSON array
	Brand          string
	MDI            string
	SharepointURL  string
	SPF            string
	Raw            string // full recon JSON
}

// DockerHost is a configured Docker endpoint (local socket or remote tcp/http).
type DockerHost struct {
	ID         int64
	GUID       string
	Name       string
	Kind       string // HostLocal | HostRemote
	Endpoint   string // unix:///var/run/docker.sock | tcp://host:2376
	TLSCA      string // PEM (remote TLS, optional)
	TLSCert    string
	TLSKey     string
	Enabled    bool
	Status     string // HostUnknown | HostHealthy | HostUnreachable
	Version    string
	ImageReady bool
	LastCheck  *time.Time
	CreatedAt  time.Time
}

// Wordlist is a named list of lines (users or passwords) stored on disk under
// the data directory. Source is "upload" or "url".
type Wordlist struct {
	ID        int64
	GUID      string
	Name      string
	Kind      string // WordlistUsers | WordlistPasswords
	Source    string
	URL       string // when Source == "url"
	Filename  string // relative to the wordlists dir, e.g. "<guid>.txt"
	Lines     int    // non-empty line count
	Size      int64  // bytes on disk
	CreatedAt time.Time
}

// WebhookHeader is a custom header on a webhook. When Secret is true the value
// is masked in the UI (never re-shown) and only sent on the request.
type WebhookHeader struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

// Webhook alerts an external system when a credential is found.
type Webhook struct {
	ID           int64
	GUID         string
	Name         string
	Enabled      bool
	Event        string // e.g. "credential_found"
	URL          string
	Method       string
	ContentType  string // application/json | application/x-www-form-urlencoded | custom
	BodyTemplate string // with {username},{password},{domain},{ip},{campaign},{instance},{recipient}
	Recipients   []string
	Headers      []WebhookHeader
	CreatedAt    time.Time
}

// ExternalCall is one outbound HTTP request/response captured inside a sprayer
// container (by the requests/httpx shim) and merged into the local audit trail.
// Secrets are pre-masked by the container. InstanceID identifies the ephemeral
// Docker instance; SrcRowID is the container-side fingerprint for idempotent sync.
type ExternalCall struct {
	ID          int64
	CreatedAt   time.Time
	InstanceID  string
	HostID      int64
	CampaignID  int64
	JobID       int64
	Provider    string
	Context     string
	Method      string
	URL         string
	RemoteIP    string
	StatusCode  int
	DurationMS  int
	ReqHeaders  string // JSON (masked)
	ReqPayload  string // JSON (masked/truncated)
	RespPayload string // JSON (masked/truncated)
	Error       string
	SrcRowID    string
}

// SprayPool groups execution policy (concurrency, delays, Tor/proxy, host set).
type SprayPool struct {
	ID           int64
	GUID         string
	Name         string
	Simultaneous int // concurrent containers
	DelayMinMS   int
	DelayMaxMS   int
	UseTor       bool
	Proxy        string // optional external proxy
	IncludeHosts string // CSV of host GUIDs ("" = all enabled)
	ExcludeHosts string
	// Lines (credentials/users) per container, by campaign mode. The worker
	// splits the target list into jobs of this size.
	SprayMinLines int
	SprayMaxLines int
	EnumMinLines  int
	EnumMaxLines  int
	CreatedAt     time.Time
}
