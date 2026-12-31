package orchestrator

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/helviojunior/shadowspray/pkg/dockerx"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

type fakeRunner struct {
	mu    sync.Mutex
	calls int
	fn    func(name string) (*dockerx.RunResult, error)
}

func (f *fakeRunner) EnsureImage(ctx context.Context, host *spraydb.DockerHost, imageRef, version string) (bool, error) {
	return false, nil
}

func (f *fakeRunner) Run(ctx context.Context, host *spraydb.DockerHost, plan *sprayer.Plan, name string, sink dockerx.LogSink) (*dockerx.RunResult, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if sink != nil {
		sink("stdout", []byte("running "+name+"\n"))
	}
	return f.fn(name)
}

func validResult() *dockerx.RunResult {
	return &dockerx.RunResult{Collected: map[string][]byte{
		"valid_logins.txt": []byte("bob@acme.com:Winter2025\n"),
		"tor_info.json":    []byte(`{"IsTor":false,"IP":"1.2.3.4"}`),
	}}
}

func fastCfg() Config {
	return Config{PollInterval: 10 * time.Millisecond, HeartbeatInterval: 10 * time.Millisecond,
		OrphanTimeout: time.Hour, DefaultMaxTries: 5}
}

func seed(t *testing.T, s *spraydb.Store, nJobs int) *spraydb.Campaign {
	t.Helper()
	host := &spraydb.DockerHost{Name: "h1", Kind: spraydb.HostLocal, Endpoint: "unix:///x", Enabled: true}
	if err := s.CreateDockerHost(host); err != nil {
		t.Fatal(err)
	}
	pool := &spraydb.SprayPool{Name: "p", Simultaneous: 2}
	if err := s.CreateSprayPool(pool); err != nil {
		t.Fatal(err)
	}
	camp := &spraydb.Campaign{Name: "acme", Mode: spraydb.ModeSpray, Domain: "acme.com",
		Sprayer: "trevorspray", Profile: spraydb.ProfileDirect, PoolID: pool.ID, MaxTries: 3}
	if err := s.CreateCampaign(camp); err != nil {
		t.Fatal(err)
	}
	jobs := make([]*spraydb.Job, nJobs)
	for i := 0; i < nJobs; i++ {
		jobs[i] = &spraydb.Job{CampaignID: camp.ID, Index: i, TargetFile: "spray.txt", Content: "bob@acme.com:Winter2025"}
	}
	if err := s.CreateJobs(jobs); err != nil {
		t.Fatal(err)
	}
	return camp
}

func openStore(t *testing.T) *spraydb.Store {
	t.Helper()
	s, err := spraydb.Open(t.TempDir() + "/shadowspray.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestRunCampaignHappyPath(t *testing.T) {
	s := openStore(t)
	camp := seed(t, s, 4)
	fr := &fakeRunner{fn: func(string) (*dockerx.RunResult, error) { return validResult(), nil }}

	o := New(s, fr, fastCfg())
	if err := o.RunCampaign(context.Background(), camp.ID); err != nil {
		t.Fatal(err)
	}

	stats, _ := s.JobStats(camp.ID)
	if stats[spraydb.JobCompleted] != 4 {
		t.Fatalf("expected 4 completed, got %+v", stats)
	}
	got, _ := s.GetCampaign(camp.ID)
	if got.Status != spraydb.CampaignCompleted {
		t.Fatalf("campaign status: %s", got.Status)
	}
	creds, _ := s.ListCredentials(camp.ID)
	if len(creds) != 1 { // dedup: same bob credential across jobs
		t.Fatalf("expected 1 deduped credential, got %d", len(creds))
	}
	// Console output captured.
	logs, _ := s.GlobalTail(0, false, 0, 0)
	if len(logs) == 0 {
		t.Fatal("no console output captured")
	}
}

func TestRunCampaignRetriesOnLockout(t *testing.T) {
	s := openStore(t)
	camp := seed(t, s, 1)
	// Attempt 0 (name ends _0) reports a lockout; the retry succeeds.
	fr := &fakeRunner{fn: func(name string) (*dockerx.RunResult, error) {
		if strings.HasSuffix(name, "_0") {
			return &dockerx.RunResult{Collected: map[string][]byte{
				"trevorspray.log": []byte("Do you want to continue this spray ?"),
			}}, nil
		}
		return validResult(), nil
	}}

	o := New(s, fr, fastCfg())
	if err := o.RunCampaign(context.Background(), camp.ID); err != nil {
		t.Fatal(err)
	}

	jobs, _ := s.ListJobs(camp.ID)
	if len(jobs) != 1 || jobs[0].Status != spraydb.JobCompleted {
		t.Fatalf("job not completed after retry: %+v", jobs)
	}
	if jobs[0].Attempt != 1 {
		t.Fatalf("expected attempt 1 after one retry, got %d", jobs[0].Attempt)
	}
	if fr.calls < 2 {
		t.Fatalf("expected at least 2 runner calls, got %d", fr.calls)
	}
}

func TestLockoutPersistsNonLockedAttempts(t *testing.T) {
	s := openStore(t)
	camp := seed(t, s, 1)
	// Every attempt reports a lockout, so the job exhausts its retries and fails.
	// Each run tried two combos before the lockout hit: carol got a real "invalid"
	// verdict; dave came back "locked". The non-locked attempt must be recorded;
	// the locked one must not (the account will be retried).
	lockRes := func(string) (*dockerx.RunResult, error) {
		return &dockerx.RunResult{Collected: map[string][]byte{
			"tried_logins.txt": []byte("carol@acme.com:Spring2025\ndave@acme.com:Summer2025\n"),
			"trevorspray.log": []byte(
				"[INFO] carol@acme.com:Spring2025 - AADSTS50126: Error validating credentials due to invalid username or password.\n" +
					"[INFO] dave@acme.com:Summer2025 - AADSTS50053: Account appears to be locked.\n" +
					"Do you want to continue this spray ?\n"),
			"tor_info.json": []byte(`{"IsTor":false,"IP":"1.2.3.4"}`),
		}}, nil
	}

	o := New(s, &fakeRunner{fn: lockRes}, fastCfg())
	if err := o.RunCampaign(context.Background(), camp.ID); err != nil {
		t.Fatal(err)
	}

	jobs, _ := s.ListJobs(camp.ID)
	if len(jobs) != 1 || jobs[0].Status != spraydb.JobFailed {
		t.Fatalf("job should have failed after exhausting lockout retries: %+v", jobs)
	}
	tried, err := s.ListTriedLogins(spraydb.TriedFilter{CampaignID: camp.ID})
	if err != nil {
		t.Fatal(err)
	}
	var sawCarol, sawDave bool
	for _, tr := range tried {
		switch tr.Username {
		case "carol":
			sawCarol = true
			if tr.Status != spraydb.StatusInvalid {
				t.Fatalf("carol status: want %q, got %q", spraydb.StatusInvalid, tr.Status)
			}
		case "dave":
			sawDave = true
		}
	}
	if !sawCarol {
		t.Fatal("non-locked attempt (carol) was not recorded on the lockout path")
	}
	if sawDave {
		t.Fatal("locked attempt (dave) must NOT be recorded on the lockout path")
	}
}

func TestDropFoundCreds(t *testing.T) {
	s := openStore(t)
	camp := seed(t, s, 1)
	jobs, _ := s.ListJobs(camp.ID)
	job := jobs[0]
	// email:secret lines; only the exact user+secret pair that was confirmed is
	// dropped. The same user paired with a different secret stays in the set.
	job.Content = strings.Join([]string{
		"u1@acme.com:S1",
		"hit@acme.com:S2", // confirmed -> removed
		"u2@acme.com:S1",
		"hit@acme.com:S3", // same user, different secret -> kept
	}, "\n")
	if err := s.UpdateJobContent(job.ID, job.Content); err != nil {
		t.Fatal(err)
	}

	o := New(s, nil, fastCfg())
	removed := o.dropFoundCreds(job, []sprayer.Credential{
		{Domain: "acme.com", Username: "hit", Password: "S2"},
	})
	if removed != 1 {
		t.Fatalf("expected 1 line removed, got %d", removed)
	}
	want := "u1@acme.com:S1\nu2@acme.com:S1\nhit@acme.com:S3"
	if job.Content != want {
		t.Fatalf("in-memory content mismatch:\n got %q\nwant %q", job.Content, want)
	}
	// The rewrite must be persisted so the requeued attempt reads the trimmed set.
	reloaded, err := s.GetJob(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Content != want {
		t.Fatalf("persisted content mismatch:\n got %q\nwant %q", reloaded.Content, want)
	}
}

func TestRunCampaignPauseLeavesPending(t *testing.T) {
	s := openStore(t)
	camp := seed(t, s, 6)
	// The first container run pauses the campaign; remaining jobs stay queued.
	var once sync.Once
	fr := &fakeRunner{fn: func(string) (*dockerx.RunResult, error) {
		once.Do(func() { _ = s.SetCampaignStatus(camp.ID, spraydb.CampaignPaused) })
		return validResult(), nil
	}}
	o := New(s, fr, fastCfg())
	if err := o.RunCampaign(context.Background(), camp.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetCampaign(camp.ID)
	if got.Status != spraydb.CampaignPaused {
		t.Fatalf("expected paused, got %s", got.Status)
	}
	stats, _ := s.JobStats(camp.ID)
	if stats[spraydb.JobPending] == 0 {
		t.Fatalf("expected some pending jobs after pause, got %+v", stats)
	}
}

// A user cancel carries ErrCampaignCanceled as the context cause: the campaign
// ends cancelled.
func TestRunCampaignUserCancelMarksCancelled(t *testing.T) {
	s := openStore(t)
	camp := seed(t, s, 6)
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	var once sync.Once
	fr := &fakeRunner{fn: func(string) (*dockerx.RunResult, error) {
		once.Do(func() { cancel(ErrCampaignCanceled) })
		return validResult(), nil
	}}
	o := New(s, fr, fastCfg())
	_ = o.RunCampaign(ctx, camp.ID)
	got, _ := s.GetCampaign(camp.ID)
	if got.Status != spraydb.CampaignCancelled {
		t.Fatalf("expected cancelled, got %s", got.Status)
	}
}

// The process shutting down cancels the context without that cause: the
// campaign is left paused (resumable), not cancelled.
func TestRunCampaignShutdownMarksPaused(t *testing.T) {
	s := openStore(t)
	camp := seed(t, s, 6)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var once sync.Once
	fr := &fakeRunner{fn: func(string) (*dockerx.RunResult, error) {
		once.Do(func() { cancel() })
		return validResult(), nil
	}}
	o := New(s, fr, fastCfg())
	_ = o.RunCampaign(ctx, camp.ID)
	got, _ := s.GetCampaign(camp.ID)
	if got.Status != spraydb.CampaignPaused {
		t.Fatalf("expected paused, got %s", got.Status)
	}
}

func TestRunCampaignNoHostsFails(t *testing.T) {
	s := openStore(t)
	camp := &spraydb.Campaign{Name: "x", Mode: spraydb.ModeSpray, Sprayer: "trevorspray", Profile: spraydb.ProfileDirect}
	if err := s.CreateCampaign(camp); err != nil {
		t.Fatal(err)
	}
	_ = s.CreateJobs([]*spraydb.Job{{CampaignID: camp.ID, Index: 0, TargetFile: "f", Content: "a@a.com:p"}})

	o := New(s, &fakeRunner{fn: func(string) (*dockerx.RunResult, error) { return validResult(), nil }}, fastCfg())
	if err := o.RunCampaign(context.Background(), camp.ID); err == nil {
		t.Fatal("expected failure with no hosts")
	}
	got, _ := s.GetCampaign(camp.ID)
	if got.Status != spraydb.CampaignFailed {
		t.Fatalf("expected failed campaign, got %s", got.Status)
	}
}

func TestSharedPoolGate(t *testing.T) {
	o := New(nil, nil, fastCfg())
	pool := &spraydb.SprayPool{ID: 7, Simultaneous: 10}

	// Two campaigns on the same pool share one semaphore with the same capacity,
	// so the pool's cap is an absolute total (not per-campaign).
	semA, capA, relA := o.acquirePoolGate(pool)
	semB, capB, relB := o.acquirePoolGate(pool)
	if capA != 10 || capB != 10 {
		t.Fatalf("capacity: a=%d b=%d", capA, capB)
	}
	if semA != semB {
		t.Fatal("campaigns on the same pool must share the semaphore channel")
	}
	if cap(semA) != 10 {
		t.Fatalf("shared semaphore capacity = %d, want 10", cap(semA))
	}

	// Capacity is fixed while the pool is active: a mid-flight change is ignored.
	pool.Simultaneous = 3
	semC, capC, relC := o.acquirePoolGate(pool)
	if capC != 10 || semC != semA {
		t.Fatalf("active pool must keep its capacity: cap=%d sameChan=%v", capC, semC == semA)
	}
	relC()
	relB()
	relA() // last release drops the gate

	// Once idle, the next campaign picks up the new capacity.
	semD, capD, relD := o.acquirePoolGate(pool)
	defer relD()
	if capD != 3 || cap(semD) != 3 {
		t.Fatalf("idle pool should adopt new capacity: cap=%d chan=%d", capD, cap(semD))
	}
	if semD == semA {
		t.Fatal("a fresh gate should be a new channel")
	}
}

// peakRunner tracks the maximum number of concurrent Run calls.
type peakRunner struct {
	mu   sync.Mutex
	live int
	peak int
	hold time.Duration
}

func (p *peakRunner) EnsureImage(ctx context.Context, host *spraydb.DockerHost, imageRef, version string) (bool, error) {
	return false, nil
}

func (p *peakRunner) Run(ctx context.Context, host *spraydb.DockerHost, plan *sprayer.Plan, name string, sink dockerx.LogSink) (*dockerx.RunResult, error) {
	p.mu.Lock()
	p.live++
	if p.live > p.peak {
		p.peak = p.live
	}
	p.mu.Unlock()
	time.Sleep(p.hold)
	p.mu.Lock()
	p.live--
	p.mu.Unlock()
	return validResult(), nil
}

// TestSharedPoolCapsConcurrency verifies that two campaigns on the same pool
// never run more containers at once than the pool's absolute "simultaneous" cap.
func TestSharedPoolCapsConcurrency(t *testing.T) {
	s := openStore(t)
	host := &spraydb.DockerHost{Name: "h1", Kind: spraydb.HostLocal, Endpoint: "unix:///x", Enabled: true}
	if err := s.CreateDockerHost(host); err != nil {
		t.Fatal(err)
	}
	const cap = 3
	pool := &spraydb.SprayPool{Name: "shared", Simultaneous: cap}
	if err := s.CreateSprayPool(pool); err != nil {
		t.Fatal(err)
	}
	mkCamp := func(name string, nJobs int) *spraydb.Campaign {
		c := &spraydb.Campaign{Name: name, Mode: spraydb.ModeSpray, Domain: "acme.com",
			Sprayer: "trevorspray", Profile: spraydb.ProfileDirect, PoolID: pool.ID, MaxTries: 3}
		if err := s.CreateCampaign(c); err != nil {
			t.Fatal(err)
		}
		jobs := make([]*spraydb.Job, nJobs)
		for i := 0; i < nJobs; i++ {
			jobs[i] = &spraydb.Job{CampaignID: c.ID, Index: i, TargetFile: "spray.txt", Content: "bob@acme.com:Winter2025"}
		}
		if err := s.CreateJobs(jobs); err != nil {
			t.Fatal(err)
		}
		return c
	}
	c1 := mkCamp("c1", 8)
	c2 := mkCamp("c2", 8)

	pr := &peakRunner{hold: 15 * time.Millisecond}
	o := New(s, pr, fastCfg())

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _ = o.RunCampaign(context.Background(), c1.ID) }()
	go func() { defer wg.Done(); _ = o.RunCampaign(context.Background(), c2.ID) }()
	wg.Wait()

	if pr.peak > cap {
		t.Fatalf("peak concurrency %d exceeded pool cap %d", pr.peak, cap)
	}
	if pr.peak == 0 {
		t.Fatal("no containers ran")
	}
	for _, c := range []*spraydb.Campaign{c1, c2} {
		stats, _ := s.JobStats(c.ID)
		if stats[spraydb.JobCompleted] != 8 {
			t.Fatalf("%s: expected 8 completed, got %+v", c.Name, stats)
		}
	}
}

func TestSplitLogLines(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		// A progress redraw glued to the next real line (the reported bug): the CR
		// splits them so each becomes its own prefixed row.
		{"cr-glued", "Enumerated 1 / 207 accounts\r[INFO] a@b.com - 404\n",
			[]string{"Enumerated 1 / 207 accounts", "[INFO] a@b.com - 404"}},
		// CRLF collapses to a single break (no empty row between).
		{"crlf", "line1\r\nline2\r\n", []string{"line1", "line2"}},
		// A partial line (no terminator) is kept as one segment.
		{"partial", "no newline here", []string{"no newline here"}},
		// Blank/empty segments are dropped.
		{"blanks", "\r\n\n", nil},
		{"empty", "", nil},
	}
	for _, c := range cases {
		got := splitLogLines(c.in)
		if len(got) != len(c.want) {
			t.Fatalf("%s: got %v, want %v", c.name, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%s: line %d got %q, want %q", c.name, i, got[i], c.want[i])
			}
		}
	}
}
