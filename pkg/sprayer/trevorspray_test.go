package sprayer

import "testing"

func TestPlanSpray(t *testing.T) {
	ts := &TrevorSpray{}
	pl, err := ts.Plan(Params{
		Mode: ModeSpray, Profile: ProfileFull, TargetFile: "spray_000001.txt",
		Content: []byte("a@acme.com:P@ss1\n"), InstanceID: "inst-xyz", UseTor: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if pl.Cmd[0] != "-up" || pl.Cmd[1] != "spray_000001.txt" {
		t.Fatalf("unexpected cmd: %v", pl.Cmd)
	}
	if _, ok := pl.Inputs["/u01/spray_000001.txt"]; !ok {
		t.Fatalf("spray file not staged as input: %v", pl.Inputs)
	}
	if !hasEnv(pl.Env, "SHADOWSPRAY_INSTANCE_ID=inst-xyz") || !hasEnv(pl.Env, "USE_TOR=1") {
		t.Fatalf("env missing instance id / tor flag: %v", pl.Env)
	}
}

func TestPlanSprayNoContent(t *testing.T) {
	if _, err := (&TrevorSpray{}).Plan(Params{Mode: ModeSpray, TargetFile: "x"}); err == nil {
		t.Fatal("expected error for empty spray content")
	}
}

func TestPlanTenantRecon(t *testing.T) {
	pl, err := (&TrevorSpray{}).Plan(Params{Mode: ModeTenantRecon, Domain: "acme.com", InstanceID: "i"})
	if err != nil {
		t.Fatal(err)
	}
	if pl.Cmd[0] != "--recon" || pl.Cmd[1] != "acme.com" {
		t.Fatalf("unexpected recon cmd: %v", pl.Cmd)
	}
	if _, err := (&TrevorSpray{}).Plan(Params{Mode: ModeTenantRecon}); err == nil {
		t.Fatal("expected error for recon without domain")
	}
}

func TestParseResults(t *testing.T) {
	collected := map[string][]byte{
		fileValid:    []byte("bob@acme.com:Winter2025\n\n"),
		fileTried:    []byte("bob@acme.com:Winter2025\nalice@acme.com:Spring2025\n"),
		fileExistent: []byte("bob@acme.com\nalice@acme.com\n"),
		fileLog:      []byte("some log\n" + lockoutMarker + " ?\n"),
		fileTorInfo:  []byte(`{"IsTor":true,"IP":"185.220.101.1"}`),
		fileAuditDB:  []byte("SQLITEbytes"),
	}
	o, err := (&TrevorSpray{}).Parse(Params{Mode: ModeSpray}, collected)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Valid) != 1 || o.Valid[0].Username != "bob" || o.Valid[0].Domain != "acme.com" || o.Valid[0].Password != "Winter2025" {
		t.Fatalf("valid parse wrong: %+v", o.Valid)
	}
	if len(o.Tried) != 2 {
		t.Fatalf("tried parse wrong: %+v", o.Tried)
	}
	// Existent/user-exists is a user-enumeration concept; spray mode does not
	// produce it.
	if len(o.Existent) != 0 {
		t.Fatalf("spray should not produce existent: %+v", o.Existent)
	}
	if !o.Locked {
		t.Fatal("lockout not detected")
	}
	if o.SrcIP != "185.220.101.1" || !o.IsTorIP {
		t.Fatalf("tor info wrong: %q tor=%v", o.SrcIP, o.IsTorIP)
	}
	if string(o.AuditDB) != "SQLITEbytes" {
		t.Fatal("audit db not carried")
	}
}

func TestParseSprayStatuses(t *testing.T) {
	collected := map[string][]byte{
		// Every attempted combo is in tried_logins; the log carries the verdict.
		fileTried: []byte(
			"bob@acme.com:Winter2025\n" +
				"guilherme.endo@viveo.com.br:Mafra@2026\n" +
				"carol@acme.com:Spring2025\n"),
		fileLog: []byte(
			"[INFO] bob@acme.com:Winter2025 - AADSTS50126: Error validating credentials due to invalid username or password.\n" +
				"[INFO] guilherme.endo@viveo.com.br:Mafra@2026 - AADSTS50034: User does not exist.\n" +
				"[INFO] carol@acme.com:Spring2025 - AADSTS50053: Account appears to be locked.\n"),
	}
	o, err := (&TrevorSpray{}).Parse(Params{Mode: ModeSpray, Domain: "acme.com"}, collected)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Tried{}
	for _, tr := range o.Tried {
		got[tr.Username] = tr
	}
	if len(o.Tried) != 3 {
		t.Fatalf("want 3 attempts, got %+v", o.Tried)
	}
	if got["bob"].Status != invalidStatus {
		t.Fatalf("bob should be invalid: %+v", got["bob"])
	}
	// The e-mail (not the '@' inside the password "Mafra@2026") is the username.
	if g := got["guilherme.endo"]; g.Status != userNotExistsStatus || g.Domain != "viveo.com.br" || g.Password != "Mafra@2026" {
		t.Fatalf("guilherme should not exist, keep password: %+v", g)
	}
	if got["carol"].Status != lockedStatus {
		t.Fatalf("carol should be locked: %+v", got["carol"])
	}
}

func TestParseSprayValidMFASetup(t *testing.T) {
	// AADSTS53004 ("cannot configure MFA due to suspicious activity") is a valid
	// credential: the password worked, only MFA setup is blocked. TrevorSpray logs
	// it as an unhandled HTTP 400 and writes nothing to valid_logins.txt, so it
	// must be classified valid AND promoted to a found credential.
	collected := map[string][]byte{
		fileTried: []byte("helvio.teste@sec4us.com.br:Sec4us@2026\n"),
		fileLog: []byte("[INFO] helvio.teste@sec4us.com.br:Sec4us@2026 - HTTP 400: Got an error we haven't seen yet: " +
			"{'error': 'interaction_required', 'error_description': 'AADSTS53004: Cannot configure multi-factor " +
			"authentication methods due to suspicious activity.', 'error_codes': [53004], 'suberror': 'message_only'}\n"),
	}
	o, err := (&TrevorSpray{}).Parse(Params{Mode: ModeSpray, Domain: "sec4us.com.br"}, collected)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Tried) != 1 || o.Tried[0].Status != validStatus {
		t.Fatalf("want 1 valid attempt, got %+v", o.Tried)
	}
	if len(o.Valid) != 1 || o.Valid[0].Username != "helvio.teste" || o.Valid[0].Password != "Sec4us@2026" || o.Valid[0].Domain != "sec4us.com.br" {
		t.Fatalf("want promoted credential helvio.teste:Sec4us@2026, got %+v", o.Valid)
	}
}

func TestParseSprayMFAFalsePositiveDemotion(t *testing.T) {
	// An MFA-first tenant returns AADSTS50076 ("valid, MFA required") for EVERY
	// password of rerison, so TrevorSpray records several valid passwords for one
	// user. None can be trusted: they must be demoted out of the found credentials
	// and recorded as unconfirmed attempts. alice has a single valid password — a
	// genuine hit that must be kept as a credential.
	validTxt := "rerison.chagas@eneva.com.br:914083\n" +
		"rerison.chagas@eneva.com.br:M.j914083jm\n" +
		"rerison.chagas@eneva.com.br:MJ914083mj\n" +
		"alice@eneva.com.br:Summer2026\n"
	logTxt := "[SUCC] rerison.chagas@eneva.com.br:914083 - AADSTS50076: The response indicates MFA (Microsoft) is in use.\n" +
		"[SUCC] rerison.chagas@eneva.com.br:M.j914083jm - AADSTS50076: The response indicates MFA (Microsoft) is in use.\n" +
		"[SUCC] rerison.chagas@eneva.com.br:MJ914083mj - AADSTS50076: The response indicates MFA (Microsoft) is in use.\n" +
		"[SUCC] alice@eneva.com.br:Summer2026 - AADSTS50076: The response indicates MFA (Microsoft) is in use.\n"
	collected := map[string][]byte{
		fileValid: []byte(validTxt),
		fileTried: []byte(validTxt),
		fileLog:   []byte(logTxt),
	}
	o, err := (&TrevorSpray{}).Parse(Params{Mode: ModeSpray, Domain: "eneva.com.br"}, collected)
	if err != nil {
		t.Fatal(err)
	}
	// Only alice survives as a credential; rerison (3 valid passwords) is demoted.
	if len(o.Valid) != 1 || o.Valid[0].Username != "alice" || o.Valid[0].Password != "Summer2026" {
		t.Fatalf("want only alice:Summer2026 valid, got %+v", o.Valid)
	}
	// rerison's three combos are now unconfirmed attempts (not "Valid credential").
	rerison := map[string]string{}
	for _, tr := range o.Tried {
		if tr.Username == "rerison.chagas" {
			rerison[tr.Password] = tr.Status
		}
		if tr.Username == "rerison.chagas" && tr.Status == validStatus {
			t.Fatalf("demoted combo still marked valid: %+v", tr)
		}
	}
	for _, pw := range []string{"914083", "M.j914083jm", "MJ914083mj"} {
		if rerison[pw] != mfaUnconfirmedStatus {
			t.Fatalf("combo %q want %q, got %q", pw, mfaUnconfirmedStatus, rerison[pw])
		}
	}
}

func TestParseSprayStripsAnsiFromPassword(t *testing.T) {
	// TrevorSpray paints its log; an end-of-line colour reset glued onto the
	// password must not be captured into it (it would duplicate the clean combo and,
	// if promoted, store a credential with a bogus password). Both the real ESC and
	// the caret-notation "^[" form the log pipeline stores must be stripped.
	esc := "\x1b"
	collected := map[string][]byte{
		fileTried: []byte("bob@acme.com:Winter2025\n"),
		fileLog: []byte(
			esc + "[1;32m[SUCC]" + esc + "[0m bob@acme.com:Winter2025 - AADSTS50076: MFA in use." + esc + "[0m\n" +
				"^[[1;32m[SUCC]^[[0m bob@acme.com:Winter2025^[[0m\n"),
	}
	o, err := (&TrevorSpray{}).Parse(Params{Mode: ModeSpray, Domain: "acme.com"}, collected)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Tried) != 1 {
		t.Fatalf("ANSI codes produced duplicate/polluted attempts: %+v", o.Tried)
	}
	if o.Tried[0].Password != "Winter2025" {
		t.Fatalf("password polluted by ANSI: %q", o.Tried[0].Password)
	}
	if len(o.Valid) != 1 || o.Valid[0].Password != "Winter2025" {
		t.Fatalf("valid credential polluted by ANSI: %+v", o.Valid)
	}
}

func TestParseSprayDefaultsInvalid(t *testing.T) {
	// A tried combo with no matching log verdict defaults to "invalid".
	collected := map[string][]byte{
		fileTried: []byte("dan@acme.com:Autumn2025\n"),
		fileLog:   []byte("some unrelated log line\n"),
	}
	o, err := (&TrevorSpray{}).Parse(Params{Mode: ModeSpray, Domain: "acme.com"}, collected)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Tried) != 1 || o.Tried[0].Status != invalidStatus {
		t.Fatalf("want 1 invalid attempt, got %+v", o.Tried)
	}
}

func TestParseUserEnum(t *testing.T) {
	collected := map[string][]byte{
		fileValidUsers: []byte("alice@acme.com\n"),
		fileAuditDB:    []byte("db"),
	}
	// Job input had three users; only alice is valid.
	p := Params{Mode: ModeUserEnum, Domain: "acme.com",
		Content: []byte("alice@acme.com\nbob@acme.com\ncarol@acme.com\n")}
	o, err := (&TrevorSpray{}).Parse(p, collected)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Tried) != 3 {
		t.Fatalf("want 3 attempts, got %+v", o.Tried)
	}
	got := map[string]string{}
	for _, tr := range o.Tried {
		got[tr.Username] = tr.Status
	}
	if got["alice"] != userExistsStatus {
		t.Fatalf("alice should exist: %v", got)
	}
	if got["bob"] != userNotExistsStatus || got["carol"] != userNotExistsStatus {
		t.Fatalf("bob/carol should not exist: %v", got)
	}
}

func TestParseTenant(t *testing.T) {
	// parseTenant extracts only the cheap, reliable bits from the text log
	// (brand, SharePoint URL, SPF). The authoritative tenant id/name/namespace
	// come from the structured azmap/getuserrealm responses in the audit DB.
	log := []byte("[SUCC] Found tenant names: \"acmecorp\"\n" +
		"TXT: \"v=spf1 include:spf.protection.outlook.com -all\"\n" +
		"https://acmecorp-my.sharepoint.com/personal/x\n")
	o, err := (&TrevorSpray{}).Parse(Params{Mode: ModeTenantRecon, Domain: "acme.com"}, map[string][]byte{fileLog: log})
	if err != nil {
		t.Fatal(err)
	}
	if o.Tenant == nil {
		t.Fatal("nil tenant")
	}
	if o.Tenant.Brand != "acmecorp" {
		t.Fatalf("brand wrong: %q", o.Tenant.Brand)
	}
	if o.Tenant.SharepointURL != "https://acmecorp-my.sharepoint.com" {
		t.Fatalf("sharepoint wrong: %q", o.Tenant.SharepointURL)
	}
	if o.Tenant.SPF != "v=spf1 include:spf.protection.outlook.com -all" {
		t.Fatalf("spf wrong: %q", o.Tenant.SPF)
	}
}

func TestEnrichTenant(t *testing.T) {
	ten := &Tenant{Domain: "viveo.com.br", Brand: "cmhospitalar"}
	az := []byte(`{"tenant_id":"c97b6507","tenant_name":"cmhospitalar","brand_name":"VIVEO",
		"related_domains":["alminhana.com.br","microsoftonline-p.com","viveo.com.br","azimute.med.br"]}`)
	realm := []byte(`{"NameSpaceType":"Managed","FederationBrandName":"VIVEO"}`)
	enrichTenant(ten, az, realm)
	if ten.TenantID != "c97b6507" || ten.TenantName != "cmhospitalar" || ten.Brand != "VIVEO" {
		t.Fatalf("ids/brand wrong: %+v", ten)
	}
	if ten.NamespaceType != "Managed" || ten.AuthURL != "" {
		t.Fatalf("namespace/auth wrong: %+v", ten)
	}
	// microsoftonline-p.com (MS noise) and the own domain are filtered out.
	if ten.RelatedDomains != `["alminhana.com.br","azimute.med.br"]` {
		t.Fatalf("related domains wrong: %q", ten.RelatedDomains)
	}
}

func TestRegistry(t *testing.T) {
	if Get("trevorspray") == nil {
		t.Fatal("trevorspray not registered")
	}
}

func hasEnv(env []string, want string) bool {
	for _, e := range env {
		if e == want {
			return true
		}
	}
	return false
}
