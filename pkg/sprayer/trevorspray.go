package sprayer

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

func init() { Register(&TrevorSpray{}) }

// workDir is the in-container working directory (ENTRYPOINT runs trevorspray here).
const workDir = "/u01"

// Result file basenames the container produces (under trevorspray_result/) plus
// the Tor info and the per-instance audit DB.
const (
	fileValid      = "valid_logins.txt"    // successful spray credentials
	fileTried      = "tried_logins.txt"    // every attempted user:password
	fileValidUsers = "valid_usernames.txt" // enumerated valid users (TrevorSpray)
	fileExistent   = "existent_users.txt"  // legacy o365spray name (fallback)
	fileLog        = "trevorspray.log"
	fileTorInfo    = "tor_info.json"
	fileAuditDB    = "audit.db"
	fileTenantAz   = "tenant_azmap.json" // azmap tenant response (shim-dumped)
	fileTenantRL   = "tenant_realm.json" // getuserrealm response (shim-dumped)
)

// lockoutMarker in the log means too many accounts looked locked; retry later.
const lockoutMarker = "Do you want to continue this spray"

// TrevorSpray is the default sprayer plugin: it drives the BlackLantern
// TrevorSpray engine inside the container built from docker/trevorspray.
//
// The container ENTRYPOINT (run.sh) wraps trevorspray with Tor/proxychains (in
// the "full" profile), generates/persists the instance UUID, fetches the public
// IP via a Python script, and records every outbound request into audit.db via
// the requests/httpx shim. We only hand it the arguments and read back the files.
type TrevorSpray struct{}

func (t *TrevorSpray) Name() string { return "trevorspray" }

// Plan builds the container execution for a job. No bind-mount: the spray file
// is streamed in via Inputs; results are copied back from Collect.
func (t *TrevorSpray) Plan(p Params) (*Plan, error) {
	image := ImageName(FuncTrevorSpray, p.Version)

	env := []string{
		"SHADOWSPRAY_INSTANCE_ID=" + p.InstanceID,
		"SHADOWSPRAY_AUDIT_DB=" + workDir + "/" + fileAuditDB,
		// Unbuffer Python stdout/stderr so every attempt line streams to the live
		// console immediately (a non-TTY container otherwise block-buffers output).
		"PYTHONUNBUFFERED=1",
	}
	if p.UseTor {
		env = append(env, "USE_TOR=1")
	} else {
		env = append(env, "USE_TOR=0")
	}
	if p.Proxy != "" {
		env = append(env, "PROXY="+p.Proxy)
	}

	pl := &Plan{
		Image:   image,
		Env:     env,
		WorkDir: workDir,
		Inputs:  map[string][]byte{},
		// run.sh writes results under trevorspray_result/ and drops tor_info.json
		// and audit.db in the workdir; collect all three.
		Collect: []string{
			workDir + "/trevorspray_result",
			workDir + "/" + fileTorInfo,
			workDir + "/" + fileAuditDB,
		},
	}

	switch p.Mode {
	case ModeSpray, ModeCredential:
		// Both modes feed TrevorSpray a file of user:password lines (-up). The
		// difference is only how the lines are generated: spray sprays every
		// password across all users, while credential tries the exact pairs.
		if len(p.Content) == 0 {
			return nil, fmt.Errorf("trevorspray: spray job has no target content")
		}
		pl.Inputs[workDir+"/"+p.TargetFile] = p.Content
		// o365spray invocation: trevorspray -up <file> (user:password pairs).
		pl.Cmd = []string{"-up", p.TargetFile}

	case ModeUserEnum:
		// User enumeration. TrevorSpray requires --recon AND --users together,
		// and selects the technique with -ue (teams_photo|seamless_sso|onedrive).
		// We pass -ue explicitly (and set TREVOR_userenum_method as a fallback) so
		// it never falls back to the interactive method prompt, which blocks in a
		// non-interactive container.
		if len(p.Content) == 0 {
			return nil, fmt.Errorf("trevorspray: user-enum job has no users")
		}
		method := NormalizeEnumMethod(p.Method)
		pl.Inputs[workDir+"/"+p.TargetFile] = p.Content
		pl.Env = append(pl.Env, "TREVOR_userenum_method="+method)
		pl.Cmd = []string{"--recon", p.Domain, "-u", p.TargetFile, "-ue", method}

	case ModeTenantRecon:
		if p.Domain == "" {
			return nil, fmt.Errorf("trevorspray: tenant-recon requires a domain")
		}
		// Tenant enumeration — direct profile (no Tor) is the usual default.
		pl.Cmd = []string{"--recon", p.Domain}
		pl.Cmd = appendMethod(pl.Cmd, p.Method)

	default:
		return nil, fmt.Errorf("trevorspray: unknown mode %q", p.Mode)
	}
	return pl, nil
}

// EnumMethods are the TrevorSpray user-enumeration techniques.
var EnumMethods = []string{"onedrive", "teams_photo", "seamless_sso"}

// NormalizeEnumMethod validates the user-enum method, defaulting to onedrive.
// Exported so the orchestrator and API can record/match the method that a
// user-enum verdict was produced with (same-user re-tests with a different
// method are allowed).
func NormalizeEnumMethod(m string) string {
	m = strings.TrimSpace(strings.ToLower(m))
	for _, v := range EnumMethods {
		if m == v {
			return m
		}
	}
	return "onedrive"
}

func appendMethod(cmd []string, method string) []string {
	method = strings.TrimSpace(method)
	if method == "" {
		return cmd
	}
	// Method may carry extra flags, space-separated.
	return append(cmd, strings.Fields(method)...)
}

// Parse reads the collected files (keyed by basename) into an Outcome.
func (t *TrevorSpray) Parse(p Params, collected map[string][]byte) (*Outcome, error) {
	o := &Outcome{}

	if p.Mode == ModeUserEnum {
		parseUserEnum(p, collected, o)
	} else {
		// Classify every attempt from the log (AADSTS code -> status). A tried
		// combo with no classification defaults to "invalid email or password"
		// (it was attempted and did not succeed). Non-existent/locked verdicts let
		// ShouldSkipCombo drop those users from future sprays and enumerations.
		// Computed first so it can veto valid_logins.txt entries the log refutes.
		statusByCombo := parseSprayStatuses(collected[fileLog])
		validSet := map[string]bool{}
		for _, line := range lines(collected[fileValid]) {
			c, ok := parseCombo(line)
			if !ok {
				continue
			}
			key := comboKey(c.Username+"@"+c.Domain, c.Password)
			// The per-combo log verdict is authoritative: valid_logins.txt is a flat
			// user:password list carrying no evidence, and TrevorSpray can write a
			// combo there that its own attempt line shows failed (e.g. a flaky Tor
			// exit returning a bogus 200, or an inconsistent engine write). If the
			// log explicitly classifies this exact combo as a failed attempt
			// (invalid / non-existent), it is a false positive — do not report it as
			// a found credential. A combo the log confirms valid, or never mentions,
			// is still trusted from valid_logins.txt.
			if a, ok := statusByCombo[key]; ok && (a.Status == invalidStatus || a.Status == userNotExistsStatus) {
				continue
			}
			o.Valid = append(o.Valid, Credential{Domain: c.Domain, Username: c.Username, Password: c.Password})
			validSet[key] = true
		}
		// Promote log-classified valid credentials (e.g. AADSTS53003/53004 — the
		// password is correct, only MFA/Conditional-Access interaction is required)
		// that TrevorSpray did not write to valid_logins.txt, so they surface as
		// found credentials and not merely as a "Valid credential" attempt.
		for key, a := range statusByCombo {
			if a.Status == validStatus && !validSet[key] {
				o.Valid = append(o.Valid, Credential{Domain: a.Domain, Username: a.Username, Password: a.Password})
				validSet[key] = true
			}
		}
		seen := map[string]bool{}
		for _, line := range lines(collected[fileTried]) {
			c, ok := parseCombo(line)
			if !ok {
				continue
			}
			key := comboKey(c.Username+"@"+c.Domain, c.Password)
			seen[key] = true
			status := invalidStatus
			if a, ok := statusByCombo[key]; ok {
				status = a.Status
			}
			o.Tried = append(o.Tried, Tried{Domain: c.Domain, Username: c.Username, Password: c.Password, Status: status})
		}
		// Log-classified attempts missing from tried_logins.txt (e.g. non-existent
		// users TrevorSpray never records as a login) still need their verdict.
		for key, a := range statusByCombo {
			if !seen[key] {
				o.Tried = append(o.Tried, Tried{Domain: a.Domain, Username: a.Username, Password: a.Password, Status: a.Status})
			}
		}
		demoteMFAFalsePositives(o)
	}

	// Lockout detection from the log.
	if log := collected[fileLog]; len(log) > 0 && strings.Contains(string(log), lockoutMarker) {
		o.Locked = true
	}

	// Source IP from tor_info.json ({"IsTor":true,"IP":"..."}).
	if raw := collected[fileTorInfo]; len(raw) > 0 {
		var ti struct {
			IsTor bool   `json:"IsTor"`
			IP    string `json:"IP"`
		}
		if json.Unmarshal(raw, &ti) == nil && strings.TrimSpace(ti.IP) != "" {
			o.SrcIP, o.IsTorIP = strings.TrimSpace(ti.IP), ti.IsTor
		}
	}

	// Tenant recon: parse the text log (brand/SharePoint/SPF) then enrich
	// authoritatively from the structured azmap + getuserrealm responses the
	// shim dumped to the results dir (reliably collected, unlike the audit DB).
	if p.Mode == ModeTenantRecon {
		o.Tenant = parseTenant(p.Domain, collected[fileLog])
		enrichTenant(o.Tenant, collected[fileTenantAz], collected[fileTenantRL])
	}

	o.AuditDB = collected[fileAuditDB]
	existent := len(o.Existent)
	if p.Mode == ModeUserEnum {
		existent = 0
		for _, tr := range o.Tried {
			if tr.Status == userExistsStatus {
				existent++
			}
		}
	}
	o.Summary = fmt.Sprintf(`{"valid":%d,"tried":%d,"existent":%d}`, len(o.Valid), len(o.Tried), existent)
	return o, nil
}

const (
	userExistsStatus    = "User exists"
	userNotExistsStatus = "User does not exist"
	invalidStatus       = "Invalid email or password"
	// lockedStatus MUST equal spraydb.StatusLocked so the anti-lockout gate keeps
	// retrying locked attempts instead of treating them as "already tried".
	lockedStatus = "Account appears to be locked."
	// validStatus marks a combo TrevorSpray reported as a valid credential
	// (e.g. AADSTS53003: "valid credential, but blocked by Conditional Access").
	validStatus = "Valid credential"
	// mfaUnconfirmedStatus marks a combo that came back valid (AADSTS50076, MFA
	// required) but cannot be trusted as the account's password: an MFA-first
	// tenant returns the same "valid" verdict for every password, so when a single
	// user yields more than one valid password they are all demoted from found
	// credentials to this unconfirmed attempt verdict (see the demotion in Parse).
	// MUST equal spraydb.StatusMFAUnconfirmed so the UI/filters agree on the value.
	mfaUnconfirmedStatus = "MFA (unconfirmed)"
)

// demoteMFAFalsePositives drops users that came back valid for more than one
// distinct password and re-files their combos as unconfirmed attempts.
//
// An MFA-first Microsoft tenant challenges MFA before (or instead of) validating
// the password, so Azure returns AADSTS50076 ("valid, MFA required") for EVERY
// password of such an account. TrevorSpray records each as valid, which would
// otherwise store several different "valid" passwords for one user. A real
// account has exactly one password; more than one valid password for the same
// user therefore means the responses are identical for right and wrong guesses
// and none can be trusted as the credential. Such users are removed from
// o.Valid (so the Credentials list stays truthful) and their combos are recorded
// in o.Tried with mfaUnconfirmedStatus (so the attempt tracking still shows what
// was tried). A user with a single valid password is a genuine hit, untouched.
func demoteMFAFalsePositives(o *Outcome) {
	userKey := func(domain, username string) string {
		return strings.ToLower(username) + "@" + strings.ToLower(domain)
	}
	pwPerUser := map[string]map[string]struct{}{}
	for _, c := range o.Valid {
		uk := userKey(c.Domain, c.Username)
		if pwPerUser[uk] == nil {
			pwPerUser[uk] = map[string]struct{}{}
		}
		pwPerUser[uk][c.Password] = struct{}{}
	}
	demote := map[string]bool{}
	for uk, pws := range pwPerUser {
		if len(pws) > 1 {
			demote[uk] = true
		}
	}
	if len(demote) == 0 {
		return
	}

	// Keep only the non-demoted credentials.
	kept := make([]Credential, 0, len(o.Valid))
	for _, c := range o.Valid {
		if demote[userKey(c.Domain, c.Username)] {
			continue
		}
		kept = append(kept, c)
	}

	// Re-flag the demoted combos already present in the attempt list (they carry a
	// "Valid credential" verdict) and remember which combos the list holds.
	triedKeys := map[string]bool{}
	for i := range o.Tried {
		uk := userKey(o.Tried[i].Domain, o.Tried[i].Username)
		triedKeys[comboKey(uk, o.Tried[i].Password)] = true
		if demote[uk] && o.Tried[i].Status == validStatus {
			o.Tried[i].Status = mfaUnconfirmedStatus
		}
	}
	// Add any demoted combo that was in valid_logins.txt but never made it into the
	// attempt list, so every demoted password is still tracked as an attempt.
	for _, c := range o.Valid {
		uk := userKey(c.Domain, c.Username)
		if !demote[uk] {
			continue
		}
		if k := comboKey(uk, c.Password); !triedKeys[k] {
			o.Tried = append(o.Tried, Tried{Domain: c.Domain, Username: c.Username, Password: c.Password, Status: mfaUnconfirmedStatus})
			triedKeys[k] = true
		}
	}
	o.Valid = kept
}

// parseUserEnum records every enumerated user as a "User exists"/"User does not
// exist" attempt. The valid set is TrevorSpray's valid_usernames.txt (plus the
// legacy existent_users.txt); every other user from the job's input list is
// marked non-existent. This exists/does-not-exist verdict is produced ONLY for
// the user-enumeration mode.
func parseUserEnum(p Params, collected map[string][]byte, o *Outcome) {
	valid := map[string]bool{}
	for _, f := range []string{fileValidUsers, fileExistent} {
		for _, line := range lines(collected[f]) {
			if u := strings.TrimSpace(line); u != "" && !strings.HasPrefix(u, "#") {
				valid[strings.ToLower(u)] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, line := range lines(p.Content) {
		u := strings.TrimSpace(line)
		key := strings.ToLower(u)
		if u == "" || strings.HasPrefix(u, "#") || seen[key] {
			continue
		}
		seen[key] = true
		status := userNotExistsStatus
		if valid[key] {
			status = userExistsStatus
		}
		user, dom := u, p.Domain
		if at := strings.LastIndexByte(u, '@'); at > 0 {
			user, dom = u[:at], strings.ToLower(u[at+1:])
		}
		o.Tried = append(o.Tried, Tried{Domain: dom, Username: user, Status: status})
	}
}

// attemptRE captures the "email:password" prefix of a TrevorSpray log attempt
// line, e.g. "guilherme.endo@viveo.com.br:Mafra@2026 - AADSTS50034: ...". The
// password is taken as the non-space run after the colon, so a password with an
// '@' (like "Mafra@2026") is captured intact and never confused for the e-mail.
var attemptRE = regexp.MustCompile(`([A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}):(\S+)`)

// comboKey normalises an (email, password) pair for de-duplication.
func comboKey(email, password string) string {
	return strings.ToLower(strings.TrimSpace(email)) + "\x00" + password
}

// sprayAttempt is one classified spray log line.
type sprayAttempt struct{ Domain, Username, Password, Status string }

// classifyStatus maps an Azure AD error in a spray log line to one of the three
// spray outcomes. Returns "" when the line is not a classifiable verdict.
func classifyStatus(line string) string {
	l := strings.ToLower(line)
	switch {
	// Valid first: these are genuine hits (correct password) that TrevorSpray may
	// not record as a success. AADSTS53003 ("valid credential, but blocked by
	// Conditional Access") and AADSTS53004 ("cannot configure MFA due to
	// suspicious activity" — the password worked, only MFA setup is blocked) both
	// confirm the credential, as do TrevorSpray's [SUCC] lines. This must precede
	// the locked case because the 53003 message contains "blocked", which includes
	// the substring "locked".
	case strings.Contains(line, "AADSTS53003") || strings.Contains(line, "AADSTS53004") || strings.Contains(l, "valid credential") || strings.Contains(line, "[SUCC]"):
		return validStatus
	case strings.Contains(line, "AADSTS50034") || strings.Contains(l, "does not exist"):
		return userNotExistsStatus
	// Match the account-locked code / phrase, NOT a bare "locked" (which also
	// matches "blocked" in the AADSTS53003 message above).
	case strings.Contains(line, "AADSTS50053") || strings.Contains(l, "account is locked") || strings.Contains(l, "account locked"):
		return lockedStatus
	case strings.Contains(line, "AADSTS50126") || strings.Contains(l, "invalid username or password"):
		return invalidStatus
	}
	return ""
}

// statusSeverity orders statuses so the most significant verdict wins when the
// same combo is logged more than once (locked > not-exist > invalid).
func statusSeverity(s string) int {
	switch s {
	case validStatus:
		return 4 // a valid credential wins over any other verdict for the combo
	case lockedStatus:
		return 3
	case userNotExistsStatus:
		return 2
	case invalidStatus:
		return 1
	}
	return 0
}

// parseSprayStatuses classifies every attempt line in a spray/credential log,
// keyed by comboKey(email, password), keeping the most significant verdict per
// combo.
func parseSprayStatuses(log []byte) map[string]sprayAttempt {
	out := map[string]sprayAttempt{}
	if len(log) == 0 {
		return out
	}
	for _, raw := range strings.Split(string(log), "\n") {
		// Strip ANSI SGR colour codes first: TrevorSpray paints its log, and an
		// end-of-line reset glued straight onto the password (e.g. "...:P@ss\x1b[0m")
		// would otherwise be captured into the password by the \S+ group — producing
		// a polluted combo that duplicates the clean one and, if promoted, a credential
		// with a bogus password.
		line := stripANSI(raw)
		status := classifyStatus(line)
		if status == "" {
			continue
		}
		m := attemptRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		email, password := strings.ToLower(m[1]), m[2]
		user, dom := email, ""
		if at := strings.LastIndexByte(email, '@'); at > 0 {
			user, dom = email[:at], email[at+1:]
		}
		key := comboKey(email, password)
		if cur, ok := out[key]; ok && statusSeverity(cur.Status) >= statusSeverity(status) {
			continue
		}
		out[key] = sprayAttempt{Domain: dom, Username: user, Password: password, Status: status}
	}
	return out
}

// combo is a parsed login attempt line.
type combo struct{ Domain, Username, Password string }

// parseCombo understands the two formats TrevorSpray writes:
//   - pipe-delimited:  "MSOL|https://.../token|user@domain|password"  (its
//     tried_logins.txt / valid_logins.txt format; "None" password = no password)
//   - plain:           "user@domain:password"
//
// It locates the e-mail field (the one containing '@') and takes the password
// as the field right after it, so the module/URL prefix never leaks into the
// username column.
func parseCombo(line string) (combo, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return combo{}, false
	}

	var email, pass string
	if strings.Contains(line, "|") {
		parts := strings.Split(line, "|")
		idx := -1
		for i, f := range parts {
			if strings.Contains(f, "@") {
				idx = i
				break
			}
		}
		if idx < 0 {
			return combo{}, false // no e-mail field -> not a usable attempt
		}
		email = strings.TrimSpace(parts[idx])
		if idx+1 < len(parts) {
			pass = strings.TrimSpace(parts[idx+1])
		}
	} else {
		email, pass, _ = strings.Cut(line, ":")
		email = strings.TrimSpace(email)
		pass = strings.TrimSpace(pass)
	}
	if strings.EqualFold(pass, "None") {
		pass = ""
	}
	at := strings.LastIndexByte(email, '@')
	if at <= 0 {
		return combo{Username: email, Password: pass}, email != ""
	}
	return combo{Username: email[:at], Domain: strings.ToLower(email[at+1:]), Password: pass}, true
}

func lines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	return strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
}

// parseTenant extracts a best-effort tenant summary from the recon log. The raw
// log is always retained so nothing is lost if the format shifts.
// ANSI SGR escape sequences the recon/spray tools emit; stripped before parsing
// so colour codes never leak into the extracted values (a reset glued onto a
// password would otherwise be captured into it). Both forms are matched: a real
// ESC (0x1b) and the two-character caret notation "^[" that the log pipeline
// stores in place of the ESC byte.
var ansiRe = regexp.MustCompile(`(?:\x1b|\^\[)\[[0-9;]*m`)

var (
	spRe       = regexp.MustCompile(`(?i)https://[a-z0-9-]+\.sharepoint\.com`)
	onmsRe     = regexp.MustCompile(`(?i)([a-z0-9-]+)\.onmicrosoft\.com`)
	spfRe      = regexp.MustCompile(`(?i)v=spf1[^"']*`)
	domainRe   = regexp.MustCompile(`(?i)\b([a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}\b`)
	tenantGUID = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
)

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

// Microsoft/Azure/Office infrastructure domains — noise in a tenant's "related
// domains" (they appear in every tenant's recon), so they are filtered out.
var msDomainSuffixes = []string{
	"microsoft.com", "microsoftonline.com", "microsoftazuread-sso.com",
	"windows.net", "windows.com", "office.com", "office365.com", "office.net",
	"outlook.com", "live.com", "sharepoint.com", "onmicrosoft.com",
	"msauth.net", "msftauth.net", "msauthimages.net", "msftauthimages.net",
	"msidentity.com", "msecnd.net", "gfx.ms", "azure.com", "azure.net",
	"azureedge.net", "azure-api.net", "azurefd.net", "azmap.dev", "bing.com",
	"skype.com", "trafficmanager.net", "cloudapp.net", "aadcdn.com",
	"msecnd.net", "measure.office.net",
}

// IsNoiseDomain reports whether a discovered token is a Microsoft-owned domain
// or not a real domain at all (e.g. "userrealm.json"), so it should not be shown
// as a client's related domain.
func IsNoiseDomain(d string) bool {
	d = strings.ToLower(strings.TrimSuffix(d, "."))
	for _, t := range []string{".json", ".xml", ".txt", ".html", ".htm", ".js", ".css"} {
		if strings.HasSuffix(d, t) {
			return true
		}
	}
	// Truncated/odd tokens where the last label is literally "microsoft".
	if strings.HasSuffix(d, ".microsoft") || d == "microsoft" || strings.HasPrefix(d, "microsoft.") {
		return true
	}
	// Substring markers catch MS-infra variants that aren't a clean suffix match,
	// e.g. "microsoftonline-p.com", "aadcdn.msftauth.net".
	for _, m := range []string{"microsoftonline", "microsoftazuread", "msftauth", "msauth", "msidentity", "msftidentity", "msecnd", "aadcdn", "office365", "onmicrosoft", "windowsazure"} {
		if strings.Contains(d, m) {
			return true
		}
	}
	for _, s := range msDomainSuffixes {
		if d == s || strings.HasSuffix(d, "."+s) {
			return true
		}
	}
	return false
}

// enrichTenant fills the tenant's authoritative fields from the structured
// azmap (tenant id/name/brand/related domains) and getuserrealm (namespace type,
// federation brand, auth URL/STS) JSON responses dumped by the audit shim.
func enrichTenant(t *Tenant, azJSON, realmJSON []byte) {
	if t == nil {
		return
	}
	if len(azJSON) > 0 {
		var a struct {
			TenantID       string   `json:"tenant_id"`
			TenantName     string   `json:"tenant_name"`
			BrandName      string   `json:"brand_name"`
			RelatedDomains []string `json:"related_domains"`
		}
		if json.Unmarshal(azJSON, &a) == nil {
			if a.TenantID != "" {
				t.TenantID = a.TenantID
			}
			if a.TenantName != "" {
				t.TenantName = a.TenantName
			}
			if a.BrandName != "" {
				t.Brand = a.BrandName
			}
			set := map[string]struct{}{}
			for _, d := range a.RelatedDomains {
				d = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(d, ".")))
				if d != "" && d != strings.ToLower(t.Domain) && !IsNoiseDomain(d) {
					set[d] = struct{}{}
				}
			}
			if len(set) > 0 {
				out := make([]string, 0, len(set))
				for d := range set {
					out = append(out, d)
				}
				sort.Strings(out)
				if b, err := json.Marshal(out); err == nil {
					t.RelatedDomains = string(b)
				}
			}
		}
	}
	if len(realmJSON) > 0 {
		var r struct {
			NameSpaceType       string `json:"NameSpaceType"`
			FederationBrandName string `json:"FederationBrandName"`
			AuthURL             string `json:"AuthURL"`
			STSAuthURL          string `json:"STSAuthURL"`
		}
		if json.Unmarshal(realmJSON, &r) == nil {
			if r.NameSpaceType != "" {
				t.NamespaceType = r.NameSpaceType
			}
			if r.FederationBrandName != "" && t.Brand == "" {
				t.Brand = r.FederationBrandName
			}
			t.AuthURL = r.AuthURL
			if r.STSAuthURL != "" {
				t.STS = r.STSAuthURL
			} else {
				t.STS = r.AuthURL
			}
		}
	}
}

// parseTenant extracts a best-effort tenant summary from the recon log. The raw
// log is always retained so nothing is lost if the format shifts.
func parseTenant(domain string, log []byte) *Tenant {
	t := &Tenant{Domain: domain, Raw: string(log)}
	related := map[string]struct{}{}
	for _, rawLn := range lines(log) {
		ln := strings.TrimSpace(stripANSI(rawLn))
		if ln == "" {
			continue
		}
		low := strings.ToLower(ln)
		// Only a couple of cheap, specific heuristics from the log — the reliable
		// fields (tenant id/name, brand, namespace, auth url, related domains) are
		// filled authoritatively from the structured azmap/getuserrealm responses
		// in the audit DB (orchestrator enrichTenantFromAudit). Loose log matching
		// here previously captured whole DEBUG dumps / request-id GUIDs.
		if strings.Contains(low, "found tenant name") && t.Brand == "" {
			if m := regexp.MustCompile(`"([^"]+)"`).FindStringSubmatch(ln); m != nil {
				t.Brand = m[1]
			}
		}

		// SharePoint URL (explicit in the output if present).
		if t.SharepointURL == "" {
			if m := spRe.FindString(ln); m != "" {
				t.SharepointURL = m
			}
		}
		// SPF record from a TXT line.
		if t.SPF == "" {
			if m := spfRe.FindString(ln); m != "" {
				t.SPF = strings.Trim(strings.TrimSpace(m), `"'`)
			}
		}
		// Brand fallback from onmicrosoft references.
		if m := onmsRe.FindStringSubmatch(ln); m != nil {
			if t.Brand == "" {
				t.Brand = m[1]
			}
		}
		// Collect FQDNs mentioned on "domain"/"related" lines as related domains.
		if strings.Contains(low, "domain") || strings.Contains(low, "federat") {
			for _, d := range domainRe.FindAllString(low, -1) {
				d = strings.TrimSuffix(d, ".")
				if d != domain && !IsNoiseDomain(d) {
					related[d] = struct{}{}
				}
			}
		}
	}

	// Derive the SharePoint URL from the tenant brand when not printed directly.
	if t.SharepointURL == "" && t.Brand != "" {
		t.SharepointURL = "https://" + strings.ToLower(t.Brand) + ".sharepoint.com"
	}
	if len(related) > 0 {
		ds := make([]string, 0, len(related))
		for d := range related {
			ds = append(ds, d)
		}
		sort.Strings(ds)
		if b, err := json.Marshal(ds); err == nil {
			t.RelatedDomains = string(b)
		}
	}
	return t
}

func afterColon(s string) string {
	if _, v, ok := strings.Cut(s, ":"); ok {
		return strings.TrimSpace(v)
	}
	return ""
}
