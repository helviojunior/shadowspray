// Package sprayer defines the pluggable spray/enum/recon engine abstraction.
//
// A Sprayer turns a job into a container execution Plan (image, command, env,
// input files to stream in, output paths to pull back) and parses the collected
// result files into a structured Outcome. It is intentionally decoupled from the
// database and the Docker runner so each piece is unit-testable on its own.
package sprayer

// Mode selects what a job does.
type Mode string

const (
	ModeSpray       Mode = "spray"        // password spraying (users × passwords)
	ModeCredential  Mode = "credential"   // credential stuffing (user:password pairs)
	ModeUserEnum    Mode = "user-enum"    // valid-user enumeration
	ModeTenantRecon Mode = "tenant-recon" // O365 tenant enumeration
	ModeMFACheck    Mode = "mfa-check"    // O365 MFA/Conditional-Access gap matrix for one credential
)

// Profile selects the container flavour.
type Profile string

const (
	ProfileFull   Profile = "full"          // Tor/proxychains in the container
	ProfileDirect Profile = "python-direto" // plain Python image, no Tor
)

// Params describe one job to plan/parse.
type Params struct {
	Mode       Mode
	Profile    Profile
	Domain     string
	Method     string // sprayer-specific module/engine (optional)
	TargetFile string // logical spray file name, e.g. "spray_000001.txt"
	Content    []byte // spray file bytes (email:password lines); empty for recon
	InstanceID string // ephemeral Docker instance UUID, injected into the container
	Version    string // app version -> versioned image tag (e.g. "1.2.3")
	UseTor     bool
	Proxy      string // optional external proxy

	// --- mfa-check only ---
	User     string // full UPN of the credential to test (user@domain)
	Password string // its password, passed to the container via O365_PASSWORD (never argv)
	// MFALegacyAuthoritative is the credential's client's verdict policy: when true,
	// the gap-matrix trusts the legacy protocols over the OAuth signal for
	// credential validity (added as --legacy-authoritative), applied only when no
	// token was issued.
	MFALegacyAuthoritative bool
}

// Image repository and per-function image names: shadowspray/<function>:<version>,
// so a built image is reused across runs of the same version.
const (
	ImageRepo            = "shadowspray"
	FuncTrevorSpray      = "trevorspray"
	FuncO365MFAGapMatrix = "o365_mfa_gap_matrix"
)

// Funcs lists every per-function image the app builds/manages on a host.
var Funcs = []string{FuncTrevorSpray, FuncO365MFAGapMatrix}

// ImageName builds the versioned image reference for a function.
func ImageName(fn, version string) string {
	if version == "" {
		version = "dev"
	}
	return ImageRepo + "/" + fn + ":" + version
}

// Plan is what the Docker runner must execute. Inputs are streamed into the
// container (no bind-mount); Collect lists container paths to copy back out.
type Plan struct {
	Image   string
	Cmd     []string
	Env     []string
	Inputs  map[string][]byte // container path -> content
	WorkDir string
	Collect []string // container paths/dirs to copy back
}

// Credential is a valid login found.
type Credential struct{ Domain, Username, Password, IP string }

// Tried is one attempt / enum verdict.
type Tried struct{ Domain, Username, Password, IP, Status string }

// Tenant is an O365 tenant recon result.
type Tenant struct {
	Domain, TenantName, TenantID, NamespaceType   string
	AuthURL, STS, Brand, MDI, RelatedDomains, Raw string
	SharepointURL, SPF                            string
}

// Outcome is the parsed result of a job run.
type Outcome struct {
	Valid    []Credential
	Tried    []Tried
	Existent []string
	Tenant   *Tenant
	SrcIP    string
	IsTorIP  bool
	Locked   bool       // lockout detected -> the orchestrator should retry
	AuditDB  []byte     // per-instance SQLite audit trail, to merge into external_calls
	Summary  string     // short JSON-ish counts
	MFA      *MFAResult // O365 MFA gap-matrix verdict (ModeMFACheck only)
}

// MFAResult is the parsed verdict of an O365 MFA gap-matrix run against one
// credential.
type MFAResult struct {
	CredentialValid bool     // preflight reached a valid signal (token / MFA / CA block)
	FalsePositive   bool     // preflight proved the credential wrong (invalid password / unknown user)
	BypassMFA       bool     // valid AND at least one channel accepted the password without MFA
	TokenGaps       []string // resources that issued a token without MFA
	LegacyAccepted  []string // legacy protocols that accepted the password (e.g. "SMTP AUTH")
	PreflightCode   string   // AADSTS code of the preflight (e.g. AADSTS50034 / AADSTS50076)
	Report          []byte   // the raw report.json for systematic parsing
}

// Sprayer is one spray/enum/recon engine plugin.
type Sprayer interface {
	Name() string
	Plan(p Params) (*Plan, error)
	Parse(p Params, collected map[string][]byte) (*Outcome, error)
}

// Registry of available sprayers by name.
var registry = map[string]Sprayer{}

// Register adds a sprayer plugin (called from plugin init()).
func Register(s Sprayer) { registry[s.Name()] = s }

// Get returns a registered sprayer, or nil.
func Get(name string) Sprayer { return registry[name] }

// Names lists registered sprayer names.
func Names() []string {
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	return out
}
