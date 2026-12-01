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

func TestParseSprayNonExistent(t *testing.T) {
	collected := map[string][]byte{
		fileTried: []byte("bob@acme.com:Winter2025\n"),
		fileLog: []byte(
			"[INFO] bob@acme.com:Winter2025 - valid login attempt\n" +
				"[INFO] guilherme.endo@viveo.com.br:Mafra@2026 - AADSTS50034: User does not exist.\n" +
				"[INFO] guilherme.endo@viveo.com.br:Outra@2027 - AADSTS50034: User does not exist.\n"),
	}
	o, err := (&TrevorSpray{}).Parse(Params{Mode: ModeSpray, Domain: "acme.com"}, collected)
	if err != nil {
		t.Fatal(err)
	}
	var nonExist []Tried
	for _, tr := range o.Tried {
		if tr.Status == userNotExistsStatus {
			nonExist = append(nonExist, tr)
		}
	}
	// One deduped non-existent verdict, with the e-mail (not the password's '@').
	if len(nonExist) != 1 {
		t.Fatalf("want 1 non-existent verdict, got %+v", nonExist)
	}
	if nonExist[0].Username != "guilherme.endo" || nonExist[0].Domain != "viveo.com.br" {
		t.Fatalf("wrong user/domain: %+v", nonExist[0])
	}
	if nonExist[0].Password != "" {
		t.Fatalf("non-existent verdict should carry no password: %+v", nonExist[0])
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
