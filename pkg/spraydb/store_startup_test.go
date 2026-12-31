package spraydb

import "testing"

// CancelOrphanJobs must cancel non-terminal jobs whose campaign is gone (missing
// row) or soft-deleted, and leave jobs of a live campaign untouched.
func TestCancelOrphanJobs(t *testing.T) {
	s := openTest(t)

	live := &Campaign{Name: "live", Mode: ModeSpray, Domain: "a.com", Sprayer: "trevorspray",
		Profile: ProfileFull, Status: CampaignDraft, LineFmt: "{email}:{password}", MaxTries: 5}
	if err := s.CreateCampaign(live); err != nil {
		t.Fatalf("create live: %v", err)
	}
	gone := &Campaign{Name: "gone", Mode: ModeSpray, Domain: "b.com", Sprayer: "trevorspray",
		Profile: ProfileFull, Status: CampaignDraft, LineFmt: "{email}:{password}", MaxTries: 5}
	if err := s.CreateCampaign(gone); err != nil {
		t.Fatalf("create gone: %v", err)
	}

	if err := s.CreateJobs([]*Job{
		{CampaignID: live.ID, Index: 0, TargetFile: "live0"},
		{CampaignID: gone.ID, Index: 0, TargetFile: "gone0"},
		{CampaignID: 999999, Index: 0, TargetFile: "orphan0"}, // campaign never existed
	}); err != nil {
		t.Fatalf("create jobs: %v", err)
	}
	// Soft-delete the "gone" campaign (its jobs stay in the queue).
	if err := s.SoftDeleteCampaign(gone.ID); err != nil {
		t.Fatalf("soft delete: %v", err)
	}

	n, err := s.CancelOrphanJobs()
	if err != nil {
		t.Fatalf("cancel orphans: %v", err)
	}
	if n != 2 {
		t.Fatalf("cancelled %d orphan jobs, want 2 (soft-deleted + missing)", n)
	}

	assertStatus := func(campaignID int64, file, want string) {
		jobs, err := s.ListJobs(campaignID)
		if err != nil {
			t.Fatalf("list %d: %v", campaignID, err)
		}
		for _, j := range jobs {
			if j.TargetFile == file {
				if j.Status != want {
					t.Fatalf("job %s status=%s, want %s", file, j.Status, want)
				}
				return
			}
		}
		t.Fatalf("job %s not found", file)
	}
	assertStatus(live.ID, "live0", JobPending)   // live campaign untouched
	assertStatus(gone.ID, "gone0", JobCancelled) // soft-deleted campaign
	assertStatus(999999, "orphan0", JobCancelled)

	// Idempotent: a second run cancels nothing.
	if n2, err := s.CancelOrphanJobs(); err != nil || n2 != 0 {
		t.Fatalf("second run cancelled %d (err %v), want 0", n2, err)
	}
}

// RecoverMFAChecksOnStartup must fail interrupted (pending/running) checks and
// leave terminal ones alone.
func TestRecoverMFAChecksOnStartup(t *testing.T) {
	s := openTest(t)

	id, _, err := s.InsertCredentialReturning(&Credential{CampaignID: 1, Username: "u", Password: "p"})
	if err != nil {
		t.Fatalf("insert cred: %v", err)
	}

	pending, _ := s.CreateMFACheck(id, 1)
	running, _ := s.CreateMFACheck(id, 1)
	_ = s.StartMFACheck(running, "inst-x")
	done, _ := s.CreateMFACheck(id, 1)
	_ = s.FinishMFACheck(done, MFACompleted, true, false, false, "{}", "")

	n, err := s.RecoverMFAChecksOnStartup()
	if err != nil {
		t.Fatalf("recover mfa: %v", err)
	}
	if n != 2 {
		t.Fatalf("recovered %d checks, want 2 (pending + running)", n)
	}
	for _, id := range []int64{pending, running} {
		m, err := s.GetMFACheck(id)
		if err != nil || m.Status != MFAFailed {
			t.Fatalf("check %d status=%v err=%v, want failed", id, m, err)
		}
	}
	if m, _ := s.GetMFACheck(done); m.Status != MFACompleted {
		t.Fatalf("completed check was altered: %+v", m)
	}
	if n2, err := s.RecoverMFAChecksOnStartup(); err != nil || n2 != 0 {
		t.Fatalf("second run recovered %d (err %v), want 0", n2, err)
	}
}
