package sprayer

import (
	"encoding/json"
	"fmt"
	"strings"
)

func init() { Register(&O365MFAGapMatrix{}) }

// mfaResultDir is the in-container directory the check writes report.json into
// (run.sh creates it; the Plan collects it back).
const mfaResultDir = workDir + "/mfa_result"
const fileMFAReport = "report.json"

// O365MFAGapMatrix drives docker/o365_mfa_gap_matrix (o365_mfa_gap_matrix.py
// --check-all) against a single found credential to (1) confirm the credential
// is real or a false positive and (2) find MFA/Conditional-Access gaps — a
// resource that issues a token without MFA, or a legacy protocol that accepts
// the password. The password is handed to the container via O365_PASSWORD
// (never argv, never written to disk by the script).
type O365MFAGapMatrix struct{}

func (O365MFAGapMatrix) Name() string { return FuncO365MFAGapMatrix }

// Plan builds the container execution for one credential's MFA gap check.
func (O365MFAGapMatrix) Plan(p Params) (*Plan, error) {
	if strings.TrimSpace(p.User) == "" {
		return nil, fmt.Errorf("o365_mfa_gap_matrix: missing user")
	}
	if p.Password == "" {
		return nil, fmt.Errorf("o365_mfa_gap_matrix: missing password")
	}
	tenant := p.Domain
	if tenant == "" {
		if at := strings.LastIndexByte(p.User, '@'); at > 0 {
			tenant = p.User[at+1:]
		}
	}

	env := []string{
		"SHADOWSPRAY_INSTANCE_ID=" + p.InstanceID,
		"SHADOWSPRAY_AUDIT_DB=" + workDir + "/" + fileAuditDB,
		"PYTHONUNBUFFERED=1",
		// The script reads the password from O365_PASSWORD; it never appears in argv.
		"O365_PASSWORD=" + p.Password,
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
		Image:   ImageName(FuncO365MFAGapMatrix, p.Version),
		Env:     env,
		WorkDir: workDir,
		Inputs:  map[string][]byte{},
		Collect: []string{
			mfaResultDir,
			workDir + "/" + fileTorInfo,
			workDir + "/" + fileAuditDB,
		},
		// --check-all runs recon + the token matrix + client-id sweep + v1 + legacy
		// protocols; --report writes the structured JSON (with the verdict block)
		// into the collected result dir.
		Cmd: []string{
			"--check-all",
			"--tenant", tenant,
			"--user", p.User,
			"--probe",
			"--report", mfaResultDir + "/" + fileMFAReport,
		},
	}
	// Per-client policy: trust the legacy protocols over the (unreliable) OAuth
	// signal for this tenant when deciding credential validity. The script applies
	// it only when no token was issued (see compute_verdict in o365_mfa_gap_matrix.py).
	if p.MFALegacyAuthoritative {
		pl.Cmd = append(pl.Cmd, "--legacy-authoritative")
	}
	return pl, nil
}

// mfaReport is the subset of report.json this parser reads: the verdict block
// the script computes (see compute_verdict in o365_mfa_gap_matrix.py).
type mfaReport struct {
	Verdict struct {
		FalsePositive   bool `json:"false_positive"`
		CredentialValid bool `json:"credential_valid"`
		MFABypass       bool `json:"mfa_bypass"`
		TokenGaps       []struct {
			Resource string `json:"resource"`
			Client   string `json:"client"`
		} `json:"token_gaps"`
		LegacyAccepted []struct {
			Protocol string `json:"protocol"`
		} `json:"legacy_accepted"`
		PreflightCodes []string `json:"preflight_codes"`
	} `json:"verdict"`
}

// Parse reads the collected report.json into an Outcome.MFA verdict, and the Tor
// egress info the same way the TrevorSpray sprayer does.
func (O365MFAGapMatrix) Parse(p Params, collected map[string][]byte) (*Outcome, error) {
	o := &Outcome{}
	raw := collected[fileMFAReport]
	res := &MFAResult{Report: raw}
	if len(raw) > 0 {
		var rep mfaReport
		if err := json.Unmarshal(raw, &rep); err == nil {
			v := rep.Verdict
			res.CredentialValid = v.CredentialValid
			res.FalsePositive = v.FalsePositive
			res.BypassMFA = v.MFABypass
			for _, g := range v.TokenGaps {
				label := g.Resource
				if g.Client != "" {
					label += " (" + g.Client + ")"
				}
				res.TokenGaps = append(res.TokenGaps, label)
			}
			for _, l := range v.LegacyAccepted {
				res.LegacyAccepted = append(res.LegacyAccepted, l.Protocol)
			}
			if len(v.PreflightCodes) > 0 {
				res.PreflightCode = v.PreflightCodes[0]
			}
		}
	}
	o.MFA = res

	// Source IP / Tor from tor_info.json ({"IsTor":true,"IP":"..."}).
	if rawTor := collected[fileTorInfo]; len(rawTor) > 0 {
		var ti struct {
			IsTor bool   `json:"IsTor"`
			IP    string `json:"IP"`
		}
		if json.Unmarshal(rawTor, &ti) == nil && strings.TrimSpace(ti.IP) != "" {
			o.SrcIP, o.IsTorIP = strings.TrimSpace(ti.IP), ti.IsTor
		}
	}
	o.AuditDB = collected[fileAuditDB]
	o.Summary = fmt.Sprintf(`{"credential_valid":%t,"false_positive":%t,"bypass_mfa":%t}`,
		res.CredentialValid, res.FalsePositive, res.BypassMFA)
	return o, nil
}
