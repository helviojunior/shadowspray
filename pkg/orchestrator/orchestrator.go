// Package orchestrator runs a campaign's jobs across a pool of Docker hosts.
//
// It replaces the o365spray Jenkins pipeline with a native Go worker pool:
// each enabled host gets `pool.Simultaneous` worker slots that claim pending
// jobs, run them in an ephemeral container (via the Runner), stream the console
// output, parse the results, merge the per-instance HTTP audit trail, and retry
// on failure/lockout. A watchdog re-queues jobs whose container died silently.
package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/helviojunior/shadowspray/pkg/log"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

// ErrCampaignCanceled is the cancellation cause set when a user cancels a
// campaign, as opposed to the process shutting down. RunCampaign uses
// context.Cause to tell the two apart: a user cancel ends the campaign as
// cancelled, while a server shutdown leaves it paused so it can be resumed.
var ErrCampaignCanceled = errors.New("campaign canceled by user")

// Config tunes the orchestrator timings.
type Config struct {
	PollInterval      time.Duration // idle wait before re-checking the queue
	HeartbeatInterval time.Duration // how often a running job refreshes its heartbeat
	OrphanTimeout     time.Duration // heartbeat age after which a running job is an orphan
	DefaultMaxTries   int           // used when a campaign sets max_tries <= 0
	Version           string        // app version -> versioned sprayer image tag
}

// DefaultConfig returns sensible timings.
func DefaultConfig() Config {
	return Config{
		PollInterval:      3 * time.Second,
		HeartbeatInterval: 20 * time.Second,
		OrphanTimeout:     3 * time.Minute,
		DefaultMaxTries:   5,
	}
}

// Notifier is told about campaign events (wired to the webhook engine).
type Notifier interface {
	CredentialFound(c sprayer.Credential, campaign *spraydb.Campaign)
	CampaignCompleted(campaign *spraydb.Campaign, summary map[string]string)
}

// Orchestrator drives campaigns.
type Orchestrator struct {
	store    *spraydb.Store
	runner   Runner
	cfg      Config
	notifier Notifier

	mu       sync.Mutex
	poolSems map[int64]*poolGate // shared per-pool concurrency gates

	// MFATrigger, when set, is called with a newly stored credential's id so an
	// automatic O365 MFA gap-matrix check runs after TrevorSpray registers a new
	// credential. Wired to the mfaManager in cmd/web.go; nil disables auto-checks.
	MFATrigger func(credentialID int64)
}

// poolGate is the concurrency semaphore shared by every campaign running on one
// pool, so the pool's "simultaneous" cap is an absolute total across campaigns.
// It is reference-counted: when the last campaign on the pool finishes, the gate
// is dropped so the next campaign recreates it with the pool's current capacity.
type poolGate struct {
	sem  chan struct{}
	cap  int
	refs int
}

// New creates an Orchestrator.
func New(store *spraydb.Store, runner Runner, cfg Config) *Orchestrator {
	return &Orchestrator{store: store, runner: runner, cfg: cfg, poolSems: map[int64]*poolGate{}}
}

func clampSim(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

// acquirePoolGate returns the semaphore shared by all campaigns on this pool
// (creating it on first use), its capacity, and a release function the caller
// must defer. Capacity is fixed while any campaign holds the gate (first-wins);
// a change to the pool's "simultaneous" takes effect once the pool goes idle.
func (o *Orchestrator) acquirePoolGate(pool *spraydb.SprayPool) (chan struct{}, int, func()) {
	n := clampSim(pool.Simultaneous)
	o.mu.Lock()
	defer o.mu.Unlock()
	g := o.poolSems[pool.ID]
	if g == nil {
		g = &poolGate{sem: make(chan struct{}, n), cap: n}
		o.poolSems[pool.ID] = g
	}
	g.refs++
	release := func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		g.refs--
		if g.refs <= 0 && o.poolSems[pool.ID] == g {
			delete(o.poolSems, pool.ID)
		}
	}
	return g.sem, g.cap, release
}

// SetNotifier wires a credential notifier (optional).
func (o *Orchestrator) SetNotifier(n Notifier) { o.notifier = n }

// RunCampaign runs a campaign to completion (blocking). It selects the enabled
// hosts for the campaign's pool, starts the worker slots and a watchdog, and
// marks the campaign completed when the queue drains.
func (o *Orchestrator) RunCampaign(ctx context.Context, campaignID int64) error {
	camp, err := o.store.GetCampaign(campaignID)
	if err != nil {
		return err
	}
	pool := o.resolvePool(camp)
	hosts, err := o.selectHosts(pool)
	if err != nil {
		return err
	}
	if len(hosts) == 0 {
		_ = o.store.SetCampaignStatus(campaignID, spraydb.CampaignFailed)
		return fmt.Errorf("no enabled Docker hosts for campaign %d", campaignID)
	}

	_ = o.store.SetCampaignStatus(campaignID, spraydb.CampaignRunning)
	log.Info("campaign started", "id", campaignID, "name", camp.Name, "hosts", len(hosts), "mode", camp.Mode)

	wctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Make sure the sprayer image exists on every host before dispatching jobs
	// (building it from the downloaded context when missing). Without this the
	// first run fails with "No such image".
	imageRef := sprayer.ImageName(sprayer.FuncTrevorSpray, o.cfg.Version)
	for _, h := range hosts {
		o.campaignLog(campaignID, fmt.Sprintf("[host %s] garantindo imagem %s…\n", h.Name, imageRef))
		bctx, bcancel := context.WithTimeout(wctx, 30*time.Minute)
		built, err := o.runner.EnsureImage(bctx, h, imageRef, o.cfg.Version)
		bcancel()
		if err != nil {
			o.campaignLog(campaignID, fmt.Sprintf("[host %s] FALHA ao preparar a imagem: %v\n", h.Name, err))
			log.Error("image ensure failed", "host", h.Name, "err", err)
		} else if built {
			o.campaignLog(campaignID, fmt.Sprintf("[host %s] imagem construída.\n", h.Name))
		} else {
			o.campaignLog(campaignID, fmt.Sprintf("[host %s] imagem já presente.\n", h.Name))
		}
	}

	// Watchdog: re-queue orphaned (silently dead) running jobs.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); o.watchdog(wctx, camp) }()

	// Concurrency comes entirely from the pool and is an ABSOLUTE total shared by
	// every campaign running on the pool: a 10-slot pool runs at most 10
	// containers even with several campaigns, which round-robin for free slots via
	// this shared semaphore. Workers block on it until a slot frees up.
	sem, maxDockers, releaseGate := o.acquirePoolGate(pool)
	defer releaseGate()
	slots := maxDockers
	log.Info("campaign concurrency", "id", campaignID, "pool", pool.Name, "simultaneous", maxDockers, "hosts", len(hosts))
	o.campaignLog(campaignID, fmt.Sprintf(
		"[orchestrator] pool %q: %d container(s) simultâneo(s) no total do pool (compartilhado entre campanhas); %d job(s) na fila (cada job = 1 container)\n",
		pool.Name, maxDockers, camp.TotalJobs))
	if want := clampSim(pool.Simultaneous); want != maxDockers {
		o.campaignLog(campaignID, fmt.Sprintf(
			"[orchestrator] aviso: o pool %q já está ativo com %d slot(s); a nova configuração (%d) terá efeito quando o pool ficar ocioso\n",
			pool.Name, maxDockers, want))
	}
	for _, h := range hosts {
		for i := 0; i < slots; i++ {
			wg.Add(1)
			go func(host *spraydb.DockerHost, slot int) {
				defer wg.Done()
				o.worker(wctx, camp, pool, host, slot, sem)
			}(h, i)
		}
	}

	// Wait for the queue to drain (workers exit) then stop the watchdog.
	o.waitDrained(wctx, campaignID)
	cancel()
	wg.Wait()

	// A paused campaign keeps its status (resumable); otherwise it completed or
	// was cancelled.
	if cur, _ := o.store.CampaignStatus(campaignID); cur == spraydb.CampaignPaused {
		log.Info("campaign paused", "id", campaignID)
		return nil
	}
	status := spraydb.CampaignCompleted
	if ctx.Err() != nil {
		// Distinguish a user cancel from the server shutting down: a user cancel
		// carries ErrCampaignCanceled as the context cause and ends the campaign
		// as cancelled; any other cancellation (the process exiting) leaves it
		// paused so a later start resumes it.
		if errors.Is(context.Cause(ctx), ErrCampaignCanceled) {
			status = spraydb.CampaignCancelled
		} else {
			status = spraydb.CampaignPaused
		}
	}
	_ = o.store.SetCampaignStatus(campaignID, status)
	log.Info("campaign finished", "id", campaignID, "status", status)

	// Reconcile the per-e-mail roster (Resultados -> E-mails) at the end of every
	// execution, so each e-mail carries its authoritative last status (a found
	// credential wins; otherwise spray overrides user-enumeration).
	if n, err := o.store.ReconcileEmailStatus(); err != nil {
		log.Warn("email-status reconcile failed", "id", campaignID, "err", err)
	} else {
		log.Info("email-status reconciled", "id", campaignID, "emails", n)
	}

	if status == spraydb.CampaignCompleted && o.notifier != nil {
		stats, _ := o.store.JobStats(campaignID)
		creds, _ := o.store.ListCredentials(campaignID)
		o.notifier.CampaignCompleted(camp, map[string]string{
			"status":    status,
			"valid":     itoa(len(creds)),
			"completed": itoa(stats[spraydb.JobCompleted]),
			"failed":    itoa(stats[spraydb.JobFailed]),
			"total":     itoa(camp.TotalJobs),
		})
	}
	return nil
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }

// worker claims and processes jobs for one host slot until the queue is fully
// drained (no pending AND no running jobs remain).
func (o *Orchestrator) worker(ctx context.Context, camp *spraydb.Campaign, pool *spraydb.SprayPool, host *spraydb.DockerHost, slot int, sem chan struct{}) {
	for {
		if ctx.Err() != nil || o.paused(camp.ID) {
			return
		}
		// Acquire a pool slot BEFORE claiming a job, so a job is only claimed and
		// marked "running" when it can actually execute. With no free slot the job
		// stays pending and the worker waits here — never a fake "running".
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		job, err := o.store.ClaimNextJob(camp.ID, host.ID)
		if err != nil {
			<-sem
			log.Error("claim job failed", "err", err)
			return
		}
		if job == nil {
			<-sem // release the slot; nothing to run right now
			if !o.hasUnfinished(camp.ID) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(o.cfg.PollInterval):
			}
			continue
		}
		o.process(ctx, camp, pool, host, job, sem) // releases the slot when done
	}
}

// levelTagRE matches TrevorSpray's bracketed level tag within a console line.
var levelTagRE = regexp.MustCompile(`\[(SUCC|INFO|WARN|ERRR|ERROR|DEBUG|CRIT|FAIL|VERB)\]`)

// trailingAnsiRE matches an ANSI SGR escape at the end of a string (used to keep
// the colour escape that immediately precedes a level tag).
var trailingAnsiRE = regexp.MustCompile(`\x1b\[[0-9;]*m$`)

// ansiForLevel returns the ANSI SGR prefix for a log level.
func ansiForLevel(level string) string {
	switch strings.ToUpper(level) {
	case "SUCC":
		return "\x1b[32m" // green
	case "INFO":
		return "\x1b[36m" // cyan
	case "WARN":
		return "\x1b[33m" // yellow
	case "ERRR", "ERROR", "FAIL", "CRIT":
		return "\x1b[31m" // red
	case "DEBUG", "VERB":
		return "\x1b[90m" // gray
	default:
		return ""
	}
}

// linesForUser extracts the console lines that mention a cracked user — the
// loot / MFA-bypass context around a valid credential — and processes each one:
// it trims everything before the first [LEVEL] tag (dropping the "Sprayed N / 1
// accounts" prefix and indentation) and wraps the line in the ANSI colour for
// that level, so the stored log renders coloured in the UI. Matches the user's
// email (username@domain), or the bare username when there is no domain,
// case-insensitively. Output is capped to stay bounded.
func linesForUser(consoleLog, username, domain string) string {
	username = strings.TrimSpace(username)
	if username == "" || consoleLog == "" {
		return ""
	}
	needle := strings.ToLower(username)
	if domain != "" {
		needle = strings.ToLower(username + "@" + domain)
	}
	var matched []string
	for _, ln := range strings.Split(consoleLog, "\n") {
		ln = strings.TrimRight(ln, "\r")
		if !strings.Contains(strings.ToLower(ln), needle) {
			continue
		}
		if loc := levelTagRE.FindStringSubmatchIndex(ln); loc != nil {
			level := ln[loc[2]:loc[3]]
			cut := loc[0]
			// Keep a colour escape that immediately precedes the tag so
			// TrevorSpray's own colouring survives; only inject our own when the
			// tag is uncoloured (plain output). Everything before is dropped
			// (the "Sprayed N / 1 accounts" prefix and indentation).
			if m := trailingAnsiRE.FindStringIndex(ln[:cut]); m != nil {
				ln = ln[m[0]:] + "\x1b[0m"
			} else {
				ln = ansiForLevel(level) + ln[cut:] + "\x1b[0m"
			}
		}
		matched = append(matched, ln)
		if len(matched) >= 500 { // safety cap
			break
		}
	}
	return strings.Join(matched, "\n")
}

// tailStr returns the last n characters of s (whole lines where possible),
// prefixed with an ellipsis when truncated. Used to keep log output bounded.
func tailStr(s string, n int) string {
	s = strings.TrimRight(s, "\n")
	if len(s) <= n {
		return s
	}
	t := s[len(s)-n:]
	if i := strings.IndexByte(t, '\n'); i >= 0 && i < len(t)-1 {
		t = t[i+1:]
	}
	return "…" + t
}

// splitLogLines breaks a raw container output chunk into individual lines,
// treating a bare carriage return (an in-place progress redraw, e.g.
// "Enumerated N / M accounts\r") as a line break just like a newline, and
// collapsing CRLF so a Windows line ending stays a single break. Empty segments
// (trailing/blank) are dropped so no prefix-only rows are stored.
func splitLogLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

// firstEmailDomain returns the domain of the first qualified e-mail found in a
// job's target content (one target per line). It backs the --recon domain for
// "all domains" user-enum jobs, whose stored campaign domain is the "*"
// sentinel rather than a concrete domain. Empty when none is found.
func firstEmailDomain(content string) string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if at := strings.LastIndexByte(line, '@'); at > 0 && at < len(line)-1 {
			return strings.ToLower(line[at+1:])
		}
	}
	return ""
}

// process runs one job: plan -> run (with live logs + heartbeat) -> parse ->
// persist / retry.
func (o *Orchestrator) process(ctx context.Context, camp *spraydb.Campaign, pool *spraydb.SprayPool, host *spraydb.DockerHost, job *spraydb.Job, sem chan struct{}) {
	// The worker already holds a pool slot for this job; release it when done.
	if sem != nil {
		defer func() { <-sem }()
	}
	instanceID := uuid.NewString()
	_ = o.store.SetJobInstance(job.ID, instanceID)
	o.sys(job, camp.ID, instanceID, fmt.Sprintf("[job %d] starting on host %q (instance %s, attempt %d)\n", job.ID, host.Name, instanceID, job.Attempt))

	sp := sprayer.Get(camp.Sprayer)
	if sp == nil {
		o.fail(job, camp, instanceID, fmt.Sprintf("unknown sprayer %q", camp.Sprayer))
		return
	}

	// Recon jobs carry their own domain in Content (one job per domain).
	domain := camp.Domain
	if camp.Mode == spraydb.ModeTenantRecon && job.Content != "" {
		domain = job.Content
	}
	// "All domains" campaigns store the "*" sentinel, not a real domain. The
	// per-line e-mails already carry their own domain (spray/credential read it
	// from each line), but user-enum's --recon needs a concrete domain, so fall
	// back to the domain of the first target e-mail in the job.
	if domain == spraydb.AllDomains {
		domain = firstEmailDomain(job.Content)
	}
	params := sprayer.Params{
		Mode:       sprayer.Mode(camp.Mode),
		Profile:    sprayer.Profile(camp.Profile),
		Domain:     domain,
		Method:     camp.Method,
		TargetFile: job.TargetFile,
		Content:    []byte(job.Content),
		InstanceID: instanceID,
		Version:    o.cfg.Version,
		UseTor:     pool.UseTor && camp.Profile == spraydb.ProfileFull,
		Proxy:      pool.Proxy,
	}
	plan, err := sp.Plan(params)
	if err != nil {
		o.fail(job, camp, instanceID, "plan: "+err.Error())
		return
	}

	// Heartbeat while running.
	hbCtx, stopHB := context.WithCancel(ctx)
	go o.heartbeat(hbCtx, job.ID)

	sink := func(stream string, chunk []byte) {
		// Store ONE log row per line. Tools end an in-place progress redraw with a
		// bare carriage return ("Enumerated N / M accounts\r"), and a single
		// container frame can carry that counter glued to the next real line. The
		// live console renders each stored row as one line with its own instance
		// prefix, so splitting here (instead of in the UI) keeps every line tagged
		// with the instance that produced it.
		for _, line := range splitLogLines(string(chunk)) {
			_, _ = o.store.AppendJobLog(job.ID, camp.ID, instanceID, stream, line)
		}
	}
	name := fmt.Sprintf("shadowspray_%d_%d_%d", camp.ID, job.ID, job.Attempt)
	log.Info("launching job container", "job", job.ID, "campaign", camp.ID, "host", host.Name, "image", plan.Image, "name", name)
	res, runErr := o.runner.Run(ctx, host, plan, name, sink)
	stopHB()

	if runErr != nil {
		// Always log run failures (retryOrFail only logs on the final attempt).
		log.Warn("job container run failed", "job", job.ID, "image", plan.Image, "err", runErr)
		o.retryOrFail(job, camp, instanceID, "run: "+runErr.Error())
		return
	}
	if res.ExitCode != 0 {
		// A non-zero exit means the sprayer container itself failed (e.g. a
		// Python/arg error). Surface it with a tail of the container output so
		// the Logs screen shows WHY, instead of a silent "finished".
		log.Warn("job container exited non-zero", "job", job.ID, "exit", res.ExitCode, "output", tailStr(string(res.Logs), 800))
	} else {
		log.Info("job container finished", "job", job.ID, "exit", res.ExitCode)
	}

	out, err := sp.Parse(params, res.Collected)
	if err != nil {
		o.retryOrFail(job, camp, instanceID, "parse: "+err.Error())
		return
	}

	// Merge the per-instance HTTP audit trail (never fatal to the job).
	if n, aerr := mergeAuditDB(o.store, out.AuditDB, instanceID, job.ID, camp.ID, host.ID); aerr != nil {
		log.Debug("audit merge failed", "job", job.ID, "err", aerr)
	} else if n > 0 {
		o.sys(job, camp.ID, instanceID, fmt.Sprintf("[job %d] merged %d audited request(s)\n", job.ID, n))
	}

	if out.Locked {
		// A lockout means the whole block gets retried. But an attempt can still
		// confirm valid credentials before the lockouts hit (e.g. a SUCC line
		// followed by AADSTS50053s). Rescue those first: report them, then drop
		// those exact user:pass lines from the block so the retry does not
		// re-spray a confirmed hit — which wastes attempts and can itself trip a
		// fresh lockout on that account. Then fall through to the normal retry.
		if len(out.Valid) > 0 {
			o.persistValid(camp, out, string(res.Logs), instanceID)
			if removed := o.dropFoundCreds(job, out.Valid); removed > 0 {
				o.sys(job, camp.ID, instanceID, fmt.Sprintf("[job %d] %d confirmed credential(s) reported and removed from the retry set\n", job.ID, removed))
			}
		}
		// Record the attempts that produced a real verdict before the block is
		// requeued, exactly as the confirmed credentials above are. The "locked"
		// rows are skipped by persistTried (those accounts were not genuinely tested
		// and the combos will be retried). Without this, every attempt made in a run
		// that ended in a lockout is lost and the attempt tracking under-reports reality.
		o.persistTried(camp, out, "")
		o.retryOrFail(job, camp, instanceID, "lockout detected")
		return
	}

	o.persist(camp, out, string(res.Logs), instanceID)
	_ = o.store.FinishJob(job.ID, spraydb.JobCompleted, out.SrcIP, out.IsTorIP, "", out.Summary)
	o.sys(job, camp.ID, instanceID, fmt.Sprintf("[job %d] completed (%s) from %s\n", job.ID, out.Summary, out.SrcIP))
}

// persist stores a job's parsed results. consoleLog is the raw container output
// (used to attach the log lines mentioning each cracked user to the credential),
// and instanceID is the Docker instance that produced the hit.
func (o *Orchestrator) persist(camp *spraydb.Campaign, out *sprayer.Outcome, consoleLog, instanceID string) {
	// Tag user-enum verdicts with the technique that produced them, so the
	// "already tested" check can be per-method (same user, different method is
	// allowed). Empty for other modes.
	enumMethod := ""
	if camp.Mode == spraydb.ModeUserEnum {
		enumMethod = sprayer.NormalizeEnumMethod(camp.Method)
	}
	o.persistValid(camp, out, consoleLog, instanceID)
	o.persistTried(camp, out, enumMethod)
	if out.Tenant != nil {
		_ = o.store.UpsertTenantInfo(&spraydb.TenantInfo{
			CampaignID: camp.ID, Domain: out.Tenant.Domain, TenantName: out.Tenant.TenantName,
			TenantID: out.Tenant.TenantID, NamespaceType: out.Tenant.NamespaceType,
			AuthURL: out.Tenant.AuthURL, STS: out.Tenant.STS, Brand: out.Tenant.Brand,
			MDI: out.Tenant.MDI, RelatedDomains: out.Tenant.RelatedDomains,
			SharepointURL: out.Tenant.SharepointURL, SPF: out.Tenant.SPF, Raw: out.Tenant.Raw,
		})
		// Register the tenant's related domains as the client's additional domains.
		if camp.ClientID != 0 && out.Tenant.RelatedDomains != "" {
			var rel []string
			if json.Unmarshal([]byte(out.Tenant.RelatedDomains), &rel) == nil && len(rel) > 0 {
				if n, err := o.store.AddClientDomains(camp.ClientID, rel); err == nil && n > 0 {
					o.campaignLog(camp.ID, fmt.Sprintf("[recon] %d domínio(s) relacionado(s) adicionado(s) ao cliente\n", n))
				}
			}
		}
	}
}

// persistTried stores a job's attempt/enum verdicts. Split out of persist so the
// lockout-retry path can record the attempts that produced a real verdict before
// the block is requeued (otherwise every attempt made in a run that ended in a
// lockout is lost, and the attempt tracking never reflects what was actually
// tried). Rows whose verdict is "locked" are never recorded, on any path: the
// account was locked rather than genuinely tested, and the combo stays eligible
// for a later retry — only the non-locked verdicts are real results.
func (o *Orchestrator) persistTried(camp *spraydb.Campaign, out *sprayer.Outcome, enumMethod string) {
	for _, tr := range out.Tried {
		if tr.Status == spraydb.StatusLocked {
			// A locked account was never genuinely tested, so its combo is not a real
			// attempt: it is skipped (and the combo stays eligible for a later retry).
			continue
		}
		ip := tr.IP
		if ip == "" {
			ip = out.SrcIP // fall back to the job's egress IP (e.g. user-enum)
		}
		_ = o.store.InsertTriedLogin(&spraydb.TriedLogin{CampaignID: camp.ID, Domain: tr.Domain, Username: tr.Username, Password: tr.Password, IP: ip, Status: tr.Status, Method: enumMethod})
	}
	for _, u := range out.Existent {
		dom := camp.Domain
		if dom == spraydb.AllDomains {
			dom = "" // the "*" sentinel is never a real domain
		}
		user := u
		if at := strings.LastIndexByte(u, '@'); at > 0 {
			user, dom = u[:at], strings.ToLower(u[at+1:])
		}
		_ = o.store.InsertTriedLogin(&spraydb.TriedLogin{CampaignID: camp.ID, Domain: dom, Username: user, IP: out.SrcIP, Status: "User exists", Method: enumMethod})
	}
}

// persistValid stores (and notifies on) the valid credentials from an outcome.
// Split out of persist so the lockout-retry path can report a hit found mid-block
// before the block is requeued.
func (o *Orchestrator) persistValid(camp *spraydb.Campaign, out *sprayer.Outcome, consoleLog, instanceID string) {
	for _, c := range out.Valid {
		ip := c.IP
		if ip == "" {
			ip = out.SrcIP // fall back to the job's egress IP (the parser doesn't set a per-credential IP)
		}
		c.IP = ip
		userLog := linesForUser(consoleLog, c.Username, c.Domain)
		credID, inserted, err := o.store.InsertCredentialReturning(&spraydb.Credential{
			CampaignID: camp.ID, Domain: c.Domain, Username: c.Username, Password: c.Password,
			IP: ip, IsTor: out.IsTorIP, InstanceID: instanceID, Log: userLog,
		})
		if o.notifier != nil {
			o.notifier.CredentialFound(c, camp)
		}
		// Automatic MFA gap-matrix check for each genuinely new credential (not a
		// dedup of one already stored). Never for the MFA-check mode itself (it
		// produces no credentials), so there is no recursion.
		if err == nil && inserted && credID != 0 && o.MFATrigger != nil {
			o.MFATrigger(credID)
		}
	}
}

// dropFoundCreds rewrites the job's spray content to remove the exact
// email:password lines of already-confirmed credentials, so a lockout retry does
// not re-spray a hit we already have (which wastes attempts and can lock the
// account). The email is matched case-insensitively, the password exactly. It
// updates both the stored job content and the in-memory job. Returns how many
// lines were removed.
func (o *Orchestrator) dropFoundCreds(job *spraydb.Job, valid []sprayer.Credential) int {
	if job.Content == "" || len(valid) == 0 {
		return 0
	}
	type key struct{ email, pass string }
	found := make(map[key]bool, len(valid))
	for _, c := range valid {
		email := strings.ToLower(c.Username)
		if c.Domain != "" {
			email = strings.ToLower(c.Username + "@" + c.Domain)
		}
		found[key{email, c.Password}] = true
	}
	kept := make([]string, 0)
	removed := 0
	for _, ln := range strings.Split(job.Content, "\n") {
		if s := strings.TrimSpace(strings.TrimRight(ln, "\r")); s != "" {
			email, pass := s, ""
			if i := strings.IndexByte(s, ':'); i >= 0 { // email never contains ':'
				email, pass = s[:i], s[i+1:]
			}
			if found[key{strings.ToLower(email), pass}] {
				removed++
				continue
			}
		}
		kept = append(kept, ln)
	}
	if removed == 0 {
		return 0
	}
	job.Content = strings.Join(kept, "\n")
	_ = o.store.UpdateJobContent(job.ID, job.Content)
	return removed
}

// retryOrFail requeues a job if it has attempts left, otherwise marks it failed.
func (o *Orchestrator) retryOrFail(job *spraydb.Job, camp *spraydb.Campaign, instanceID, reason string) {
	maxTries := o.maxTries(camp)
	if job.Attempt+1 < maxTries {
		_ = o.store.RequeueJob(job.ID)
		o.sys(job, camp.ID, instanceID, fmt.Sprintf("[job %d] %s -> requeued (attempt %d/%d)\n", job.ID, reason, job.Attempt+1, maxTries))
		return
	}
	o.fail(job, camp, instanceID, reason+" (max attempts reached)")
}

func (o *Orchestrator) fail(job *spraydb.Job, camp *spraydb.Campaign, instanceID, reason string) {
	_ = o.store.FinishJob(job.ID, spraydb.JobFailed, "", false, reason, "")
	o.sys(job, camp.ID, instanceID, fmt.Sprintf("[job %d] FAILED: %s\n", job.ID, reason))
	log.Warn("job failed", "job", job.ID, "campaign", camp.ID, "reason", reason)
}

func (o *Orchestrator) heartbeat(ctx context.Context, jobID int64) {
	t := time.NewTicker(o.cfg.HeartbeatInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = o.store.Heartbeat(jobID)
		}
	}
}

// watchdog periodically re-queues orphaned running jobs.
func (o *Orchestrator) watchdog(ctx context.Context, camp *spraydb.Campaign) {
	t := time.NewTicker(o.cfg.OrphanTimeout / 2)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			orphans, err := o.store.ReconcileOrphans(time.Now().Add(-o.cfg.OrphanTimeout))
			if err != nil {
				continue
			}
			for _, j := range orphans {
				if j.CampaignID != camp.ID {
					continue
				}
				if j.Attempt+1 < o.maxTries(camp) {
					_ = o.store.RequeueJob(j.ID)
					log.Warn("orphan job requeued", "job", j.ID)
				} else {
					_ = o.store.FinishJob(j.ID, spraydb.JobFailed, "", false, "orphaned (no heartbeat)", "")
				}
			}
		}
	}
}

func (o *Orchestrator) waitDrained(ctx context.Context, campaignID int64) {
	t := time.NewTicker(o.cfg.PollInterval)
	defer t.Stop()
	for {
		if ctx.Err() != nil || o.paused(campaignID) {
			return
		}
		if !o.hasUnfinished(campaignID) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// paused reports whether the campaign was paused (cooperative soft-stop).
func (o *Orchestrator) paused(campaignID int64) bool {
	st, err := o.store.CampaignStatus(campaignID)
	return err == nil && st == spraydb.CampaignPaused
}

func (o *Orchestrator) hasUnfinished(campaignID int64) bool {
	stats, err := o.store.JobStats(campaignID)
	if err != nil {
		return false
	}
	return stats[spraydb.JobPending]+stats[spraydb.JobRunning] > 0
}

func (o *Orchestrator) maxTries(camp *spraydb.Campaign) int {
	if camp.MaxTries > 0 {
		return camp.MaxTries
	}
	return o.cfg.DefaultMaxTries
}

func (o *Orchestrator) sys(job *spraydb.Job, campaignID int64, instanceID, msg string) {
	_, _ = o.store.AppendJobLog(job.ID, campaignID, instanceID, "system", msg)
}

// campaignLog appends a campaign-level console line (no specific job).
func (o *Orchestrator) campaignLog(campaignID int64, msg string) {
	_, _ = o.store.AppendJobLog(0, campaignID, "", "system", msg)
}

// resolvePool returns the campaign's pool or a sensible default.
func (o *Orchestrator) resolvePool(camp *spraydb.Campaign) *spraydb.SprayPool {
	if camp.PoolID != 0 {
		if p, err := o.store.GetSprayPool(camp.PoolID); err == nil {
			return p
		}
	}
	// No explicit pool: use (creating if needed) the default worker pool. There
	// is no implicit pool — every worker runs attached to a real pool row.
	if p, err := o.store.EnsureDefaultPool(); err == nil && p != nil {
		return p
	}
	return &spraydb.SprayPool{
		Name: spraydb.DefaultPoolName, Simultaneous: 1,
		SprayMinLines: 50, SprayMaxLines: 50, EnumMinLines: 50, EnumMaxLines: 50,
		UseTor: camp.Profile == spraydb.ProfileFull,
	}
}

// selectHosts returns the enabled hosts, filtered by the pool include/exclude
// GUID lists ("" include = all enabled).
func (o *Orchestrator) selectHosts(pool *spraydb.SprayPool) ([]*spraydb.DockerHost, error) {
	all, err := o.store.ListDockerHosts(true)
	if err != nil {
		return nil, err
	}
	inc := splitSet(pool.IncludeHosts)
	exc := splitSet(pool.ExcludeHosts)
	var out []*spraydb.DockerHost
	for _, h := range all {
		if len(inc) > 0 && !inc[h.GUID] {
			continue
		}
		if exc[h.GUID] {
			continue
		}
		out = append(out, h)
	}
	return out, nil
}

func splitSet(csv string) map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Split(csv, ",") {
		if s = strings.TrimSpace(s); s != "" {
			m[s] = true
		}
	}
	return m
}
