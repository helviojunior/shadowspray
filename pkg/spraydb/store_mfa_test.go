package spraydb

import "testing"

func TestMFACheckLifecycleAndCredentialVerdict(t *testing.T) {
	s := openTest(t)

	id, inserted, err := s.InsertCredentialReturning(&Credential{
		CampaignID: 7, Domain: "eneva.com.br", Username: "alice", Password: "pw", IP: "1.2.3.4",
	})
	if err != nil || !inserted || id == 0 {
		t.Fatalf("insert: id=%d inserted=%v err=%v", id, inserted, err)
	}
	// A second identical insert deduplicates and returns the same id.
	if id2, ins2, err := s.InsertCredentialReturning(&Credential{
		CampaignID: 7, Domain: "eneva.com.br", Username: "alice", Password: "pw", IP: "1.2.3.4",
	}); err != nil || ins2 || id2 != id {
		t.Fatalf("dedup: id=%d inserted=%v err=%v (want id=%d inserted=false)", id2, ins2, err, id)
	}

	checkID, err := s.CreateMFACheck(id, 7)
	if err != nil || checkID == 0 {
		t.Fatalf("create check: %v", err)
	}
	if m, _ := s.LatestMFACheck(id); m == nil || m.Status != MFAPending {
		t.Fatalf("latest after create = %+v", m)
	}
	if err := s.StartMFACheck(checkID, "inst-9"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := s.FinishMFACheck(checkID, MFACompleted, true, false, true, `{"bypass_mfa":true}`, ""); err != nil {
		t.Fatalf("finish: %v", err)
	}
	m, err := s.GetMFACheck(checkID)
	if err != nil || m.Status != MFACompleted || !m.CredentialValid || m.FalsePositive || !m.BypassMFA {
		t.Fatalf("get check = %+v err=%v", m, err)
	}
	if m.InstanceID != "inst-9" || m.EndedAt == nil {
		t.Fatalf("check instance/ended not set: %+v", m)
	}

	// Verdict written onto the credential row.
	if err := s.SetCredentialMFAVerdict(id, false, true); err != nil {
		t.Fatalf("verdict: %v", err)
	}
	cred, err := s.GetCredential(id)
	if err != nil || cred.FalsePositive || !cred.BypassMFA {
		t.Fatalf("credential verdict = %+v err=%v", cred, err)
	}

	// FillMFAStatus attaches the latest check status/instance to the list rows.
	creds, err := s.ListCredentials(7)
	if err != nil || len(creds) != 1 {
		t.Fatalf("list: %v (%d)", err, len(creds))
	}
	s.FillMFAStatus(creds)
	if creds[0].MFACheckStatus != MFACompleted || creds[0].MFACheckInstanceID != "inst-9" {
		t.Fatalf("fill mfa = %+v", creds[0])
	}
	if !creds[0].MFACredentialValid {
		t.Fatalf("fill mfa did not carry credential_valid: %+v", creds[0])
	}
	if !creds[0].BypassMFA {
		t.Fatalf("list did not carry bypass flag: %+v", creds[0])
	}
}

// ListCredentialsSearch must match the username/email, password, IP, the spray
// console log (credentials.log) and the MFA-check console log (job_logs under the
// check's instance id).
func TestListCredentialsSearch(t *testing.T) {
	s := openTest(t)

	id, _, err := s.InsertCredentialReturning(&Credential{
		CampaignID: 3, Domain: "eneva.com.br", Username: "carla", Password: "Secr3t!", IP: "203.0.113.9",
		InstanceID: "spray-inst", Log: "spray console: AADSTS50076 token issued",
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	// An MFA check for this credential, with console output under its instance id.
	checkID, err := s.CreateMFACheck(id, 3)
	if err != nil {
		t.Fatalf("create check: %v", err)
	}
	if err := s.StartMFACheck(checkID, "mfa-inst"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := s.AppendJobLog(0, 3, "mfa-inst", "system", "[mfa-check] BYPASS via SMTP legacy\n"); err != nil {
		t.Fatalf("append mfa log: %v", err)
	}

	hits := func(term string) bool {
		creds, err := s.ListCredentialsSearch(0, term)
		if err != nil {
			t.Fatalf("search %q: %v", term, err)
		}
		for _, c := range creds {
			if c.ID == id {
				return true
			}
		}
		return false
	}

	for _, term := range []string{"carla", "carla@eneva.com.br", "eneva.com.br", "Secr3t!", "203.0.113.9", "token issued", "BYPASS via SMTP"} {
		if !hits(term) {
			t.Errorf("search %q did not match the credential", term)
		}
	}
	if hits("no-such-text-anywhere") {
		t.Errorf("search matched on text present nowhere")
	}
}

// A running MFA check streams its console under job id 0, so the live console
// (GlobalTail running-only + RunningInstancesInfo) must surface it by instance id
// even though there is no running jobs row — regression for the "MFA check does
// not appear in the Console" bug.
func TestLiveConsoleShowsRunningMFACheck(t *testing.T) {
	s := openTest(t)

	id, _, err := s.InsertCredentialReturning(&Credential{
		CampaignID: 7, Domain: "eneva.com.br", Username: "bob", Password: "pw",
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	checkID, err := s.CreateMFACheck(id, 7)
	if err != nil {
		t.Fatalf("create check: %v", err)
	}
	if err := s.StartMFACheck(checkID, "mfa-inst-1"); err != nil {
		t.Fatalf("start: %v", err)
	}
	// Console output streams under job id 0 (no job row), keyed by instance id.
	if _, err := s.AppendJobLog(0, 7, "mfa-inst-1", "system", "[mfa-check] iniciando\n"); err != nil {
		t.Fatalf("append: %v", err)
	}

	logs, err := s.GlobalTail(0, true, 0, 100)
	if err != nil {
		t.Fatalf("global tail: %v", err)
	}
	if len(logs) != 1 || logs[0].InstanceID != "mfa-inst-1" {
		t.Fatalf("running tail did not surface the MFA check: %+v", logs)
	}

	infos, err := s.RunningInstancesInfo()
	if err != nil {
		t.Fatalf("running instances: %v", err)
	}
	var found *InstanceInfo
	for i := range infos {
		if infos[i].Instance == "mfa-inst-1" {
			found = &infos[i]
		}
	}
	if found == nil {
		t.Fatalf("running instance not listed: %+v", infos)
	}
	if found.Mode != "mfa-check" || found.Campaign != 7 {
		t.Fatalf("mfa instance mislabelled: %+v", found)
	}

	// Once finished, it drops out of the live console again.
	if err := s.FinishMFACheck(checkID, MFACompleted, true, false, false, "{}", ""); err != nil {
		t.Fatalf("finish: %v", err)
	}
	if logs, _ := s.GlobalTail(0, true, 0, 100); len(logs) != 0 {
		t.Fatalf("finished check still in live tail: %+v", logs)
	}
	if infos, _ := s.RunningInstancesInfo(); len(infos) != 0 {
		t.Fatalf("finished check still listed as running: %+v", infos)
	}
}
