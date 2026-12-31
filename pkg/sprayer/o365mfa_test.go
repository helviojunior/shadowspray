package sprayer

import (
	"strings"
	"testing"
)

func TestO365MFAPlan_PasswordNotInArgv(t *testing.T) {
	p := Params{
		Mode: ModeMFACheck, Domain: "eneva.com.br", User: "alice@eneva.com.br",
		Password: "S3cr3t!", InstanceID: "inst-1", Version: "1.2.3", UseTor: true,
	}
	pl, err := (O365MFAGapMatrix{}).Plan(p)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if pl.Image != "shadowspray/o365_mfa_gap_matrix:1.2.3" {
		t.Errorf("image = %q", pl.Image)
	}
	// The password must travel as O365_PASSWORD in the env, never in argv.
	for _, a := range pl.Cmd {
		if strings.Contains(a, "S3cr3t!") {
			t.Fatalf("password leaked into argv: %v", pl.Cmd)
		}
	}
	var hasPw, hasTor bool
	for _, e := range pl.Env {
		if e == "O365_PASSWORD=S3cr3t!" {
			hasPw = true
		}
		if e == "USE_TOR=1" {
			hasTor = true
		}
	}
	if !hasPw {
		t.Error("O365_PASSWORD not set in env")
	}
	if !hasTor {
		t.Error("USE_TOR=1 not set for a Tor run")
	}
	cmd := strings.Join(pl.Cmd, " ")
	for _, want := range []string{"--check-all", "--tenant eneva.com.br", "--user alice@eneva.com.br", "--report"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("cmd missing %q: %v", want, pl.Cmd)
		}
	}
}

func TestO365MFAPlan_LegacyAuthoritativeFlag(t *testing.T) {
	base := Params{Mode: ModeMFACheck, Domain: "eneva.com.br", User: "a@eneva.com.br", Password: "x", Version: "1.0.0"}

	// Off by default: the flag must not be present.
	pl, err := (O365MFAGapMatrix{}).Plan(base)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if strings.Contains(strings.Join(pl.Cmd, " "), "--legacy-authoritative") {
		t.Errorf("flag present when policy off: %v", pl.Cmd)
	}

	// On: the flag must be appended.
	on := base
	on.MFALegacyAuthoritative = true
	pl, err = (O365MFAGapMatrix{}).Plan(on)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if !strings.Contains(strings.Join(pl.Cmd, " "), "--legacy-authoritative") {
		t.Errorf("flag missing when policy on: %v", pl.Cmd)
	}
}

func TestO365MFAPlan_MissingUserOrPassword(t *testing.T) {
	if _, err := (O365MFAGapMatrix{}).Plan(Params{Mode: ModeMFACheck, Password: "x"}); err == nil {
		t.Error("expected error for missing user")
	}
	if _, err := (O365MFAGapMatrix{}).Plan(Params{Mode: ModeMFACheck, User: "a@b.com"}); err == nil {
		t.Error("expected error for missing password")
	}
}

func TestO365MFAParse_Verdicts(t *testing.T) {
	cases := []struct {
		name                         string
		report                       string
		valid, falsePositive, bypass bool
		wantCode                     string
		wantTokenGaps, wantLegacy    int
	}{
		{
			name:          "false positive",
			report:        `{"verdict":{"false_positive":true,"credential_valid":false,"mfa_bypass":false,"preflight_codes":["AADSTS50034"]}}`,
			falsePositive: true, wantCode: "AADSTS50034",
		},
		{
			name:   "valid legacy bypass",
			report: `{"verdict":{"false_positive":false,"credential_valid":true,"mfa_bypass":true,"legacy_accepted":[{"protocol":"SMTP AUTH (587/STARTTLS)"}],"preflight_codes":["AADSTS50076"]}}`,
			valid:  true, bypass: true, wantCode: "AADSTS50076", wantLegacy: 1,
		},
		{
			name:   "valid token gap",
			report: `{"verdict":{"false_positive":false,"credential_valid":true,"mfa_bypass":true,"token_gaps":[{"resource":"arm","client":"Azure CLI"}]}}`,
			valid:  true, bypass: true, wantTokenGaps: 1,
		},
		{
			name:   "valid no bypass",
			report: `{"verdict":{"false_positive":false,"credential_valid":true,"mfa_bypass":false}}`,
			valid:  true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := (O365MFAGapMatrix{}).Parse(Params{Mode: ModeMFACheck}, map[string][]byte{
				fileMFAReport: []byte(c.report),
			})
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if out.MFA == nil {
				t.Fatal("nil MFA result")
			}
			m := out.MFA
			if m.CredentialValid != c.valid || m.FalsePositive != c.falsePositive || m.BypassMFA != c.bypass {
				t.Errorf("valid=%v fp=%v bypass=%v, want %v/%v/%v", m.CredentialValid, m.FalsePositive, m.BypassMFA, c.valid, c.falsePositive, c.bypass)
			}
			if c.wantCode != "" && m.PreflightCode != c.wantCode {
				t.Errorf("code = %q, want %q", m.PreflightCode, c.wantCode)
			}
			if len(m.TokenGaps) != c.wantTokenGaps {
				t.Errorf("token gaps = %d, want %d", len(m.TokenGaps), c.wantTokenGaps)
			}
			if len(m.LegacyAccepted) != c.wantLegacy {
				t.Errorf("legacy = %d, want %d", len(m.LegacyAccepted), c.wantLegacy)
			}
		})
	}
}
