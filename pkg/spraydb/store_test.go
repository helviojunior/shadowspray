package spraydb

import (
	"path/filepath"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "shadowspray.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCampaignJobLifecycle(t *testing.T) {
	s := openTest(t)

	c := &Campaign{Name: "acme", Mode: ModeSpray, Domain: "acme.com", Sprayer: "trevorspray",
		Profile: ProfileFull, Status: CampaignDraft, LineFmt: "{email}:{password}", MaxTries: 5}
	if err := s.CreateCampaign(c); err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	if c.ID == 0 || c.GUID == "" {
		t.Fatal("campaign id/guid not set")
	}

	jobs := []*Job{
		{CampaignID: c.ID, Index: 0, TargetFile: "spray_000001.txt", Content: "a@acme.com:P@ss1"},
		{CampaignID: c.ID, Index: 1, TargetFile: "spray_000002.txt", Content: "b@acme.com:P@ss1"},
	}
	if err := s.CreateJobs(jobs); err != nil {
		t.Fatalf("create jobs: %v", err)
	}
	if err := s.SetCampaignTotalJobs(c.ID, len(jobs)); err != nil {
		t.Fatalf("total jobs: %v", err)
	}

	// Claim both jobs; a third claim must return nil (empty queue).
	j1, err := s.ClaimNextJob(c.ID, 7)
	if err != nil || j1 == nil {
		t.Fatalf("claim1: %v / %v", err, j1)
	}
	if j1.Status != JobRunning || j1.HostID != 7 {
		t.Fatalf("claim1 not running on host 7: %+v", j1)
	}
	if err := s.SetJobInstance(j1.ID, "inst-aaa"); err != nil {
		t.Fatalf("set instance: %v", err)
	}
	if _, err := s.ClaimNextJob(c.ID, 7); err != nil {
		t.Fatalf("claim2: %v", err)
	}
	j3, err := s.ClaimNextJob(c.ID, 7)
	if err != nil {
		t.Fatalf("claim3: %v", err)
	}
	if j3 != nil {
		t.Fatalf("expected empty queue, got %+v", j3)
	}

	// Finish j1 as completed.
	if err := s.FinishJob(j1.ID, JobCompleted, "203.0.113.5", true, "", `{"valid":1}`); err != nil {
		t.Fatalf("finish: %v", err)
	}
	got, err := s.GetJob(j1.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if got.Status != JobCompleted || got.SrcIP != "203.0.113.5" || !got.IsTorIP || got.InstanceID != "inst-aaa" {
		t.Fatalf("finished job wrong: %+v", got)
	}

	stats, err := s.JobStats(c.ID)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats[JobCompleted] != 1 || stats[JobRunning] != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestReconcileOrphans(t *testing.T) {
	s := openTest(t)
	c := &Campaign{Name: "x", Mode: ModeSpray, Status: CampaignRunning}
	if err := s.CreateCampaign(c); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateJobs([]*Job{{CampaignID: c.ID, Index: 0, TargetFile: "f"}}); err != nil {
		t.Fatal(err)
	}
	j, _ := s.ClaimNextJob(c.ID, 1)
	// Force a stale heartbeat.
	if _, err := s.db.Exec(`UPDATE jobs SET heartbeat_at=? WHERE id=?`, time.Now().Add(-time.Hour).Unix(), j.ID); err != nil {
		t.Fatal(err)
	}
	orphans, err := s.ReconcileOrphans(time.Now().Add(-10 * time.Minute))
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(orphans) != 1 {
		t.Fatalf("expected 1 orphan, got %d", len(orphans))
	}
	if err := s.RequeueJob(orphans[0].ID); err != nil {
		t.Fatal(err)
	}
	re, _ := s.GetJob(j.ID)
	if re.Status != JobPending || re.Attempt != 1 {
		t.Fatalf("requeue wrong: %+v", re)
	}
}

func TestDedupAndSkipCombo(t *testing.T) {
	s := openTest(t)

	// A found credential makes future combos for that user skippable.
	if err := s.InsertCredential(&Credential{CampaignID: 1, Domain: "acme.com", Username: "found", Password: "pw", IP: "1.1.1.1"}); err != nil {
		t.Fatal(err)
	}
	// Duplicate insert is ignored.
	if err := s.InsertCredential(&Credential{CampaignID: 1, Domain: "acme.com", Username: "found", Password: "pw", IP: "1.1.1.1"}); err != nil {
		t.Fatal(err)
	}
	creds, _ := s.ListCredentials(0)
	if len(creds) != 1 {
		t.Fatalf("expected 1 credential after dedup, got %d", len(creds))
	}

	// A user with a found credential is skipped (we already own the account).
	if skip, reason, err := s.ShouldSkipCombo("found@acme.com", "whatever"); err != nil || !skip {
		t.Fatalf("expected skip for found user: %v %q", err, reason)
	}

	// A user-enum "does not exist" verdict (password-less, per-method) must NOT
	// gate spraying — spray is deduped on user+password, independent of enum.
	if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "ghost", Status: StatusUserNotExist, Method: "onedrive"}); err != nil {
		t.Fatal(err)
	}
	if skip, _, _ := s.ShouldSkipCombo("ghost@acme.com", "x"); skip {
		t.Fatal("did not expect a user-enum verdict to skip a spray combo")
	}

	// Already-tried combo is skipped.
	if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "bob", Password: "P1", Status: "Invalid password"}); err != nil {
		t.Fatal(err)
	}
	if skip, _, _ := s.ShouldSkipCombo("bob@acme.com", "P1"); !skip {
		t.Fatal("expected skip for already-tried combo")
	}
	// A fresh password for the same user is not skipped.
	if skip, _, _ := s.ShouldSkipCombo("bob@acme.com", "P2"); skip {
		t.Fatal("did not expect skip for fresh combo")
	}
}

func TestHasEnumVerdict(t *testing.T) {
	s := openTest(t)
	// Record one existent and one non-existent user from a prior onedrive enum.
	if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "alice", Status: StatusUserExist, Method: "onedrive"}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "ghost", Status: StatusUserNotExist, Method: "onedrive"}); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"alice@acme.com", "ghost@acme.com", "ALICE@ACME.COM"} {
		ok, err := s.HasEnumVerdict(email, "onedrive")
		if err != nil || !ok {
			t.Fatalf("expected verdict for %q: %v %v", email, ok, err)
		}
	}
	// A different method has no verdict yet — the same user may be re-enumerated.
	if ok, _ := s.HasEnumVerdict("alice@acme.com", "seamless_sso"); ok {
		t.Fatal("did not expect a verdict for alice under a different method")
	}
	// An untested user has no verdict yet.
	if ok, _ := s.HasEnumVerdict("newguy@acme.com", "onedrive"); ok {
		t.Fatal("did not expect a verdict for an untested user")
	}
}

func TestAntiLockoutGate(t *testing.T) {
	s := openTest(t)
	s.SetGate(3, 24) // max 3 distinct passwords per user in 24h

	// Record 3 distinct passwords for bob within the window.
	for _, pw := range []string{"P1", "P2", "P3"} {
		if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "bob", Password: pw, Status: "Invalid password"}); err != nil {
			t.Fatal(err)
		}
	}
	// A 4th, new password is gated.
	if skip, reason, _ := s.ShouldSkipCombo("bob@acme.com", "P4"); !skip || reason != "password-per-user gate" {
		t.Fatalf("expected gate skip, got skip=%v reason=%q", skip, reason)
	}
	// Re-trying one already within the window is NOT gated by rule 4 — but it is
	// caught by rule 3 (already tried). A different user is unaffected.
	if skip, _, _ := s.ShouldSkipCombo("alice@acme.com", "P9"); skip {
		t.Fatal("gate should not affect a different user")
	}
	// Disabling the gate lets the new password through.
	s.SetGate(0, 24)
	if skip, _, _ := s.ShouldSkipCombo("bob@acme.com", "P4"); skip {
		t.Fatal("gate disabled but still skipping")
	}
}

func TestAntiLockoutLockedLastStatus(t *testing.T) {
	s := openTest(t)
	s.SetGate(0, 24) // password-per-user limit off; only the window matters here

	now := time.Now()
	// carl's most recent attempt within the window is a lockout -> skip the user
	// entirely, regardless of the password being tried.
	if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "carl", Password: "P1", Status: StatusInvalid, CreatedAt: now.Add(-2 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "carl", Password: "P2", Status: StatusLocked, CreatedAt: now.Add(-1 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if skip, reason, _ := s.ShouldSkipCombo("carl@acme.com", "P9"); !skip || reason != SkipReasonLocked {
		t.Fatalf("expected locked skip, got skip=%v reason=%q", skip, reason)
	}

	// A newer non-locked attempt (a later retry that went through) re-enables carl.
	if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "carl", Password: "P3", Status: StatusInvalid, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if skip, _, _ := s.ShouldSkipCombo("carl@acme.com", "P9"); skip {
		t.Fatal("a newer non-locked attempt should re-enable the user")
	}

	// A lockout OLDER than the window does not skip.
	if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "dan", Password: "P1", Status: StatusLocked, CreatedAt: now.Add(-48 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if skip, _, _ := s.ShouldSkipCombo("dan@acme.com", "P9"); skip {
		t.Fatal("a lockout older than the window should not skip")
	}

	// With the window disabled, the rule is off.
	s.SetGate(0, 0)
	if err := s.InsertTriedLogin(&TriedLogin{Domain: "acme.com", Username: "eve", Password: "P1", Status: StatusLocked, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if skip, _, _ := s.ShouldSkipCombo("eve@acme.com", "P9"); skip {
		t.Fatal("window disabled -> locked rule off")
	}
}

func TestExternalCallIdempotentMerge(t *testing.T) {
	s := openTest(t)
	call := &ExternalCall{InstanceID: "inst-1", JobID: 5, Provider: "o365", Method: "POST",
		URL: "https://login.microsoftonline.com", StatusCode: 200, SrcRowID: "42"}
	ins, err := s.InsertExternalCall(call)
	if err != nil || !ins {
		t.Fatalf("first insert: %v ins=%v", err, ins)
	}
	// Same (instance_id, src_rowid) must not duplicate.
	ins2, err := s.InsertExternalCall(call)
	if err != nil {
		t.Fatal(err)
	}
	if ins2 {
		t.Fatal("expected idempotent no-op on re-sync")
	}
	list, _ := s.ListExternalCalls(ExternalCallFilter{InstanceID: "inst-1"})
	if len(list) != 1 {
		t.Fatalf("expected 1 audited call, got %d", len(list))
	}
	insts, _ := s.DistinctInstances()
	if len(insts) != 1 || insts[0] != "inst-1" {
		t.Fatalf("distinct instances wrong: %v", insts)
	}
}

func TestJobLogsTailAndGlobal(t *testing.T) {
	s := openTest(t)
	c := &Campaign{Name: "c", Mode: ModeSpray, Status: CampaignRunning}
	if err := s.CreateCampaign(c); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateJobs([]*Job{{CampaignID: c.ID, Index: 0, TargetFile: "f"}}); err != nil {
		t.Fatal(err)
	}
	j, _ := s.ClaimNextJob(c.ID, 1) // -> running

	id1, err := s.AppendJobLog(j.ID, c.ID, "inst-1", "stdout", "line 1\n")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendJobLog(j.ID, c.ID, "inst-1", "stdout", "line 2\n"); err != nil {
		t.Fatal(err)
	}

	// Per-job tail from the start.
	all, _ := s.TailJobLog(j.ID, 0, 0)
	if len(all) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(all))
	}
	// Tail after the first id returns only the second.
	rest, _ := s.TailJobLog(j.ID, id1, 0)
	if len(rest) != 1 || rest[0].Chunk != "line 2\n" {
		t.Fatalf("tail-after wrong: %+v", rest)
	}
	// Global running-only view includes the running job's chunks.
	g, _ := s.GlobalTail(0, true, 0, 0)
	if len(g) != 2 || g[0].InstanceID != "inst-1" {
		t.Fatalf("global tail wrong: %+v", g)
	}
	// Finishing the job drops it from the running-only global view.
	if err := s.FinishJob(j.ID, JobCompleted, "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	g2, _ := s.GlobalTail(0, true, 0, 0)
	if len(g2) != 0 {
		t.Fatalf("expected no running chunks after finish, got %d", len(g2))
	}
}

func TestTenantUpsert(t *testing.T) {
	s := openTest(t)
	if err := s.UpsertTenantInfo(&TenantInfo{Domain: "acme.com", NamespaceType: "Managed", TenantID: "t1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertTenantInfo(&TenantInfo{Domain: "acme.com", NamespaceType: "Federated", TenantID: "t2"}); err != nil {
		t.Fatal(err)
	}
	var ns, tid string
	if err := s.db.QueryRow(`SELECT namespace_type, tenant_id FROM tenant_info WHERE domain=?`, "acme.com").Scan(&ns, &tid); err != nil {
		t.Fatal(err)
	}
	if ns != "Federated" || tid != "t2" {
		t.Fatalf("upsert did not update: ns=%s tid=%s", ns, tid)
	}
}

func TestRecoverJobsOnStartup(t *testing.T) {
	s := openTest(t)
	c := &Campaign{Name: "acme", Mode: ModeSpray, Domain: "acme.com", Sprayer: "trevorspray",
		Profile: ProfileFull, Status: CampaignRunning, MaxTries: 5}
	if err := s.CreateCampaign(c); err != nil {
		t.Fatal(err)
	}
	jobs := []*Job{
		{CampaignID: c.ID, Index: 0, TargetFile: "f0"},
		{CampaignID: c.ID, Index: 1, TargetFile: "f1"},
		{CampaignID: c.ID, Index: 2, TargetFile: "f2"},
	}
	if err := s.CreateJobs(jobs); err != nil {
		t.Fatal(err)
	}
	// Job 0: running with an instance (a dead container). Job 1: pending but still
	// carrying a stale instance. Job 2: pending, clean.
	j0, _ := s.ClaimNextJob(c.ID, 7) // -> running
	_ = s.SetJobInstance(j0.ID, "inst-running")
	_ = s.SetJobInstance(jobs[1].ID, "inst-stale") // job 1 stays pending

	requeued, cleared, err := s.RecoverJobsOnStartup()
	if err != nil {
		t.Fatal(err)
	}
	if requeued != 1 {
		t.Fatalf("requeued = %d, want 1", requeued)
	}
	if cleared != 1 {
		t.Fatalf("cleared = %d, want 1", cleared)
	}
	// No job should be running, and none should carry an instance ID.
	all, _ := s.ListJobs(c.ID)
	for _, j := range all {
		if j.Status == JobRunning {
			t.Fatalf("job %d still running", j.ID)
		}
		if j.InstanceID != "" {
			t.Fatalf("job %d still has instance %q", j.ID, j.InstanceID)
		}
	}
}

func TestResumableCampaignIDs(t *testing.T) {
	s := openTest(t)
	mk := func(name, status string) *Campaign {
		c := &Campaign{Name: name, Mode: ModeSpray, Domain: "x.com", Sprayer: "trevorspray",
			Profile: ProfileFull, Status: status, MaxTries: 5}
		if err := s.CreateCampaign(c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	run1 := mk("run1", CampaignRunning)
	mk("paused", CampaignPaused)
	mk("draft", CampaignDraft)
	run2 := mk("run2", CampaignRunning)
	gone := mk("gone", CampaignRunning)
	if err := s.SoftDeleteCampaign(gone.ID); err != nil {
		t.Fatal(err)
	}

	ids, err := s.ResumableCampaignIDs()
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64]bool{run1.ID: true, run2.ID: true}
	if len(ids) != 2 {
		t.Fatalf("got %v, want running non-deleted only", ids)
	}
	for _, id := range ids {
		if !want[id] {
			t.Fatalf("unexpected id %d in %v", id, ids)
		}
	}
}

func TestPauseRunningCampaigns(t *testing.T) {
	s := openTest(t)
	mk := func(name, status string) *Campaign {
		c := &Campaign{Name: name, Mode: ModeSpray, Domain: "x.com", Sprayer: "trevorspray",
			Profile: ProfileFull, Status: status, MaxTries: 5}
		if err := s.CreateCampaign(c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	run1 := mk("run1", CampaignRunning)
	run2 := mk("run2", CampaignRunning)
	draft := mk("draft", CampaignDraft)
	done := mk("done", CampaignCompleted)
	gone := mk("gone", CampaignRunning)
	if err := s.SoftDeleteCampaign(gone.ID); err != nil {
		t.Fatal(err)
	}

	n, err := s.PauseRunningCampaigns()
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("paused %d, want 2 (the live running ones)", n)
	}
	for _, c := range []*Campaign{run1, run2} {
		if st, _ := s.CampaignStatus(c.ID); st != CampaignPaused {
			t.Fatalf("campaign %q = %q, want paused", c.Name, st)
		}
	}
	// Non-running and soft-deleted campaigns are untouched.
	if st, _ := s.CampaignStatus(draft.ID); st != CampaignDraft {
		t.Fatalf("draft changed to %q", st)
	}
	if st, _ := s.CampaignStatus(done.ID); st != CampaignCompleted {
		t.Fatalf("completed changed to %q", st)
	}
	if st, _ := s.CampaignStatus(gone.ID); st != CampaignRunning {
		t.Fatalf("soft-deleted running campaign changed to %q", st)
	}
}

func TestRenameAndSetCampaignPool(t *testing.T) {
	s := openTest(t)
	c := &Campaign{Name: "before", Mode: ModeSpray, Domain: "x.com", Sprayer: "trevorspray",
		Profile: ProfileFull, Status: CampaignPaused, PoolID: 1, MaxTries: 5}
	if err := s.CreateCampaign(c); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameCampaign(c.ID, "after"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCampaignPool(c.ID, 7); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetCampaign(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "after" {
		t.Fatalf("name = %q, want after", got.Name)
	}
	if got.PoolID != 7 {
		t.Fatalf("pool_id = %d, want 7", got.PoolID)
	}
}
