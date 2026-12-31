package cmd

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/helviojunior/shadowspray/internal/ascii"
	"github.com/helviojunior/shadowspray/internal/version"
	"github.com/helviojunior/shadowspray/pkg/assets"
	"github.com/helviojunior/shadowspray/pkg/auth"
	"github.com/helviojunior/shadowspray/pkg/hostmgr"
	"github.com/helviojunior/shadowspray/pkg/log"
	"github.com/helviojunior/shadowspray/pkg/orchestrator"
	"github.com/helviojunior/shadowspray/pkg/server"
	"github.com/helviojunior/shadowspray/pkg/session"
	"github.com/helviojunior/shadowspray/pkg/sprayapi"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/tlsutil"
	"github.com/helviojunior/shadowspray/pkg/webhook"
	"github.com/helviojunior/shadowspray/pkg/wordlist"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"golang.org/x/term"
)

var webOpts = struct {
	Bind           string
	Port           int
	NoTLS          bool
	AllowCleartext bool
	AssumeYes      bool
	NoAuth         bool
	ReadOnly       bool
	Title          string
	SessionTTL     int
	AuditLog       string
	Trusted        []string
	Env            bool
}{}

var webCmd = &cobra.Command{
	Use:   "web",
	Short: "Start ShadowSpray - Password Spray Orchestrator",
	Long: ascii.LogoHelp(`Start the HTTPS web server. The UI is embedded in the binary and served
from memory. Every /api payload is encrypted end-to-end (ECDH P-256 +
AES-256-GCM, one key per session).

On first run, if <data-dir> has no certificate one is generated, and if it has
no user an "admin" account with a random password is created and printed once.`),
	Example: `
   - shadowspray web
   - shadowspray web -b 0.0.0.0 -p 8443
   - shadowspray web --no-tls          (asks for confirmation: disables payload encryption)`,
	RunE: runWeb,
}

func runWeb(cmd *cobra.Command, args []string) error {
	if webOpts.Env {
		if err := applyEnvFlags(cmd); err != nil {
			return err
		}
	}
	if webOpts.NoTLS {
		if err := confirmPlaintext(); err != nil {
			return err
		}
	}
	if err := assets.Load(); err != nil {
		return fmt.Errorf("embedded front-end: %w", err)
	}
	log.EnableTimestamps()
	trusted, err := server.ParseTrustedProxies(webOpts.Trusted)
	if err != nil {
		return fmt.Errorf("--trusted-proxy: %w", err)
	}
	if webOpts.AuditLog != "" {
		if err := log.OpenAuditFile(webOpts.AuditLog); err != nil {
			return fmt.Errorf("--audit-log: %w", err)
		}
		defer log.CloseAuditFile()
	}
	d, err := dataDir()
	if err != nil {
		return err
	}

	// users
	store, err := auth.Open(d.UsersFile())
	if err != nil {
		return err
	}
	var genUser, genPass string
	if !webOpts.NoAuth && store.Count() == 0 {
		genUser = "admin"
		if genPass, err = auth.GeneratePassword(20); err != nil {
			return err
		}
		if err := store.Set(genUser, genPass, false, false); err != nil {
			return err
		}
		log.Warn("no users found: created the initial account", "user", genUser, "file", d.UsersFile())
	}

	// TLS
	var cert *tls.Certificate
	if !webOpts.NoTLS {
		if !tlsutil.Exists(d.CertFile(), d.KeyFile()) {
			hosts := tlsutil.LocalHosts()
			if ip := net.ParseIP(webOpts.Bind); ip != nil && !ip.IsUnspecified() {
				hosts = append(hosts, webOpts.Bind)
			}
			if err := tlsutil.Generate(d.CertFile(), d.KeyFile(), tlsutil.Options{Hosts: hosts}); err != nil {
				return fmt.Errorf("generating certificate: %w", err)
			}
			log.Warn("no certificate found: generated a self-signed one (see `shadowspray create-tls`)", "path", d.TLSDir())
		}
		c, err := tlsutil.Load(d.CertFile(), d.KeyFile())
		if err != nil {
			return fmt.Errorf("loading certificate from %s: %w", d.TLSDir(), err)
		}
		cert = &c
	}

	// One SQLite database file, shared by two stores: sessions (survive
	// restarts) and the ShadowSpray control/results tables.
	db, err := session.OpenSQLite(d.DatabaseFile())
	if err != nil {
		return fmt.Errorf("database %s: %w", d.DatabaseFile(), err)
	}
	defer db.Close()
	var sessStore session.Store
	if !webOpts.NoAuth {
		sessStore = db
	}
	sdb, err := spraydb.Open(d.DatabaseFile())
	if err != nil {
		return fmt.Errorf("spray database: %w", err)
	}
	defer sdb.Close()
	sdb.LoadGateFromSettings()                         // apply the anti-lockout throttle from settings
	if _, err := sdb.EnsureDefaultPool(); err != nil { // no implicit pools: ensure a default exists
		log.Warn("could not ensure default worker pool", "err", err)
	}
	if created, err := sdb.EnsureDefaultHost(); err != nil { // auto-register a local Docker host on first run
		log.Warn("could not ensure default docker host", "err", err)
	} else if created {
		log.Info("registered default local Docker host")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Orchestrator + background campaign manager, wired into the API dispatcher.
	runner := orchestrator.NewDockerRunner()
	defer runner.Close()
	orchCfg := orchestrator.DefaultConfig()
	orchCfg.Version = version.Version // versioned sprayer image tag
	orch := orchestrator.New(sdb, runner, orchCfg)
	wh := webhook.New(sdb)
	orch.SetNotifier(wh) // fire webhooks when a credential is found
	wordlists, err := wordlist.New(d.WordlistsDir(), sdb)
	if err != nil {
		return fmt.Errorf("wordlists: %w", err)
	}
	mgr := newCampaignManager(ctx, orch)
	// MFA gap-matrix checks: run independently of the spray queue. Wire the
	// automatic post-credential trigger and the manual "Check MFA" button to it.
	mfa := newMFAManager(ctx, orch, sdb)
	orch.MFATrigger = mfa.enqueue
	builds := newBuildTracker()

	// Startup recovery: a previous process may have died leaving jobs marked
	// running (their containers are gone) and campaigns in the running state.
	// Reset stale running jobs to pending (clearing instance IDs), then pause
	// every campaign left running so a server that went down mid-run leaves them
	// paused (resumable from the UI) rather than cancelled or auto-resumed.
	if requeued, cleared, rerr := sdb.RecoverJobsOnStartup(); rerr != nil {
		log.Warn("startup job recovery failed", "err", rerr)
	} else if requeued > 0 || cleared > 0 {
		log.Info("startup job recovery", "requeued_running", requeued, "cleared_instances", cleared)
	}
	if paused, rerr := sdb.PauseRunningCampaigns(); rerr != nil {
		log.Warn("startup campaign pause failed", "err", rerr)
	} else if paused > 0 {
		log.Info("paused campaigns left running by a previous process", "count", paused)
	}
	// Orphan jobs: queued work whose campaign was removed (hard- or soft-deleted)
	// will never run — cancel it so it does not sit in the queue forever.
	if orphans, rerr := sdb.CancelOrphanJobs(); rerr != nil {
		log.Warn("startup orphan-job cleanup failed", "err", rerr)
	} else if orphans > 0 {
		log.Info("cancelled orphan jobs whose campaign was removed", "count", orphans)
	}
	// Interrupted MFA gap-matrix checks: their containers are gone and the check
	// subsystem is not resumable, so mark them failed (re-runnable from the UI)
	// rather than leaving the credential stuck "checking…".
	if mfaFailed, rerr := sdb.RecoverMFAChecksOnStartup(); rerr != nil {
		log.Warn("startup MFA-check recovery failed", "err", rerr)
	} else if mfaFailed > 0 {
		log.Info("failed interrupted MFA checks left by a previous process", "count", mfaFailed)
	}

	dispatcher := &sprayapi.API{
		Store:          sdb,
		Title:          webOpts.Title,
		Auth:           !webOpts.NoAuth,
		StartCampaign:  mgr.start,
		CancelCampaign: mgr.cancel,
		Wordlists:      wordlists,
		CheckHost: func(guid string) {
			h, err := sdb.GetDockerHostByGUID(guid)
			if err != nil {
				return
			}
			_ = hostmgr.Check(ctx, sdb, h, true)
		},
		HostImages: func(guid string) (any, error) {
			h, err := sdb.GetDockerHostByGUID(guid)
			if err != nil {
				return nil, err
			}
			return hostmgr.Images(ctx, h)
		},
		HostBuild: func(guid string, removeOld bool) {
			builds.set(guid, &buildState{Status: "building", Started: time.Now().Unix()})
			h, err := sdb.GetDockerHostByGUID(guid)
			if err != nil {
				builds.set(guid, &buildState{Status: "error", Error: err.Error(), Ended: time.Now().Unix()})
				return
			}
			res, err := hostmgr.Build(ctx, sdb, h, removeOld)
			if err != nil {
				debug := res.Debug()
				log.Warn("host image build failed", "host", h.Name, "err", err, "debug", debug)
				builds.set(guid, &buildState{Status: "error", Error: err.Error(), Debug: debug, Ended: time.Now().Unix()})
				return
			}
			builds.set(guid, &buildState{Status: "done", Image: res.Image, Removed: res.Removed, Ended: time.Now().Unix()})
		},
		HostBuildStatus: func(guid string) any { return builds.get(guid) },
		HostRemoveImage: func(guid, image string) error {
			h, err := sdb.GetDockerHostByGUID(guid)
			if err != nil {
				return err
			}
			return hostmgr.RemoveImage(ctx, h, image)
		},
		HostTest: func(guid string) (any, error) {
			h, err := sdb.GetDockerHostByGUID(guid)
			if err != nil {
				return nil, err
			}
			out, terr := hostmgr.RunTest(ctx, h)
			res := map[string]any{"ok": terr == nil, "output": out}
			if terr != nil {
				res["error"] = terr.Error()
				// Ensure the console shows something even when the container
				// produced no output (e.g. the image was missing).
				if strings.TrimSpace(out) == "" {
					res["output"] = terr.Error()
				} else {
					res["output"] = out + "\n" + terr.Error()
				}
			}
			return res, nil
		},
		TestWebhook: func(w *spraydb.Webhook) any {
			tctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			return wh.Fire(tctx, w, webhook.SampleVars())
		},
		CheckMFA:    mfa.enqueue,
		CheckMFAAll: mfa.checkAll,
		UploadBranding: func(kind, filename string, content []byte) (string, error) {
			if kind != "logo" && kind != "favicon" {
				return "", fmt.Errorf("invalid kind")
			}
			dir := d.BrandingDir()
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return "", err
			}
			ext := strings.ToLower(filepath.Ext(filename))
			if ext == "" || len(ext) > 6 {
				ext = ".png"
			}
			name := kind + ext
			if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
				return "", err
			}
			// cache-bust so the browser reloads after a re-upload
			return fmt.Sprintf("/branding/%s?t=%d", name, time.Now().Unix()), nil
		},
	}

	// Periodic host health-check (ping + image presence; no image build).
	go func() {
		t := time.NewTicker(2 * time.Minute)
		defer t.Stop()
		_ = hostmgr.CheckAll(ctx, sdb, false)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_ = hostmgr.CheckAll(ctx, sdb, false)
			}
		}
	}()

	addr := net.JoinHostPort(webOpts.Bind, strconv.Itoa(webOpts.Port))
	srv, err := server.New(server.Config{
		Addr:            addr,
		TLS:             cert,
		Plaintext:       webOpts.NoTLS,
		AllowObfuscated: webOpts.NoTLS,
		AllowCleartext:  webOpts.NoTLS && webOpts.AllowCleartext,
		NoAuth:          webOpts.NoAuth,
		ReadOnly:        webOpts.ReadOnly,
		Title:           webOpts.Title,
		SessionTTL:      time.Duration(webOpts.SessionTTL) * time.Second,
		Sessions:        sessStore,
		TrustedProxies:  trusted,
		Users:           store,
		Dispatcher:      dispatcher,
		BrandingDir:     d.BrandingDir(),
	})
	if err != nil {
		return err
	}

	printBanner(d.Root, cert != nil, genUser, genPass, store.Names())

	err = srv.ListenAndServe(ctx)
	stop()
	if ctx.Err() != nil {
		fmt.Println()
		// Graceful shutdown mid-run: pause (don't cancel) any campaign still
		// marked running, synchronously, so the state is correct even if the
		// background goroutines don't get to update it before the process exits.
		if paused, perr := sdb.PauseRunningCampaigns(); perr != nil {
			log.Warn("could not pause running campaigns on shutdown", "err", perr)
		} else if paused > 0 {
			log.Info("paused running campaigns on shutdown", "count", paused)
		}
		log.Info("stopped")
	}
	return err
}

// buildState is the status of a per-host image build (polled by the UI).
type buildState struct {
	Status  string   `json:"status"` // building | done | error
	Image   string   `json:"image"`
	Removed []string `json:"removed"`
	Error   string   `json:"error"`
	Debug   string   `json:"debug"` // build + smoke-test output, for troubleshooting a failure
	Started int64    `json:"started"`
	Ended   int64    `json:"ended"`
}

// buildTracker holds the latest build state per host GUID.
type buildTracker struct {
	mu sync.Mutex
	m  map[string]*buildState
}

func newBuildTracker() *buildTracker { return &buildTracker{m: map[string]*buildState{}} }

func (t *buildTracker) set(guid string, s *buildState) {
	t.mu.Lock()
	t.m[guid] = s
	t.mu.Unlock()
}

func (t *buildTracker) get(guid string) *buildState {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s, ok := t.m[guid]; ok {
		return s
	}
	return &buildState{Status: "idle"}
}

// campaignManager runs campaigns in the background and tracks their cancel
// functions so the API can cancel a running campaign. Each campaign's context
// is cancelled with a cause (ErrCampaignCanceled) on a user cancel, so the
// orchestrator can tell a user cancel apart from the process shutting down.
type campaignManager struct {
	ctx     context.Context
	orch    *orchestrator.Orchestrator
	mu      sync.Mutex
	running map[int64]context.CancelCauseFunc
}

func newCampaignManager(ctx context.Context, orch *orchestrator.Orchestrator) *campaignManager {
	return &campaignManager{ctx: ctx, orch: orch, running: map[int64]context.CancelCauseFunc{}}
}

func (m *campaignManager) start(id int64) {
	m.mu.Lock()
	if _, ok := m.running[id]; ok {
		m.mu.Unlock()
		return
	}
	cctx, cancel := context.WithCancelCause(m.ctx)
	m.running[id] = cancel
	m.mu.Unlock()
	go func() {
		_ = m.orch.RunCampaign(cctx, id)
		m.mu.Lock()
		delete(m.running, id)
		m.mu.Unlock()
	}()
}

func (m *campaignManager) cancel(id int64) {
	m.mu.Lock()
	if c, ok := m.running[id]; ok {
		c(orchestrator.ErrCampaignCanceled)
	}
	m.mu.Unlock()
}

// mfaManager runs O365 MFA gap-matrix checks in the background, one per
// credential at a time (an in-flight set dedups the manual button against the
// automatic post-credential trigger). Each check creates a pending mfa_checks
// row then runs it via the orchestrator; the result is written back onto the
// credential (false_positive / bypass_mfa) and the run's console streams into
// the credential's campaign Console.
type mfaManager struct {
	ctx     context.Context
	orch    *orchestrator.Orchestrator
	store   *spraydb.Store
	mu      sync.Mutex
	cond    *sync.Cond     // signalled when a slot frees or the limit changes
	limit   int            // max simultaneous MFA checks (set by "check all" from the chosen pool)
	active  int            // checks currently running
	running map[int64]bool // credential ids currently queued/checking (dedup)
}

// mfaMaxConcurrent is the default concurrency for MFA gap-matrix checks (single
// button + the automatic post-credential trigger), so a spray that finds many
// credentials does not spawn one container per credential all at once. A "check
// all" overrides it with the chosen pool's Simultaneous value.
const mfaMaxConcurrent = 2

func newMFAManager(ctx context.Context, orch *orchestrator.Orchestrator, store *spraydb.Store) *mfaManager {
	m := &mfaManager{ctx: ctx, orch: orch, store: store, limit: mfaMaxConcurrent, running: map[int64]bool{}}
	m.cond = sync.NewCond(&m.mu)
	// Wake any goroutine waiting for a slot when the server is shutting down.
	go func() {
		<-ctx.Done()
		m.mu.Lock()
		m.cond.Broadcast()
		m.mu.Unlock()
	}()
	return m
}

// setLimit changes the max simultaneous checks and wakes waiters (so raising it
// lets queued checks start immediately).
func (m *mfaManager) setLimit(n int) {
	if n < 1 {
		n = 1
	}
	m.mu.Lock()
	m.limit = n
	m.cond.Broadcast()
	m.mu.Unlock()
}

// acquire blocks until a concurrency slot is free (or the server stops). It
// returns false if the server is shutting down.
func (m *mfaManager) acquire() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for m.active >= m.limit {
		if m.ctx.Err() != nil {
			return false
		}
		m.cond.Wait()
	}
	if m.ctx.Err() != nil {
		return false
	}
	m.active++
	return true
}

func (m *mfaManager) release() {
	m.mu.Lock()
	m.active--
	m.cond.Broadcast()
	m.mu.Unlock()
}

// checkAll queues an MFA gap-matrix check for every not-yet-verified credential
// (no check yet, or a previous one that failed; already-verified and
// false-positive credentials are skipped). The chosen pool's Simultaneous value
// sets how many run at once. Returns how many checks were queued.
func (m *mfaManager) checkAll(poolID int64) (int, error) {
	pool, err := m.store.GetSprayPool(poolID)
	if err != nil {
		return 0, err
	}
	m.setLimit(pool.Simultaneous)

	creds, err := m.store.ListCredentials(0)
	if err != nil {
		return 0, err
	}
	m.store.FillMFAStatus(creds)
	n := 0
	for _, c := range creds {
		if c.FalsePositive {
			continue
		}
		switch c.MFACheckStatus {
		case spraydb.MFAPending, spraydb.MFARunning, spraydb.MFACompleted:
			continue // already verified or in progress
		}
		m.enqueue(c.ID)
		n++
	}
	return n, nil
}

func (m *mfaManager) enqueue(credentialID int64) {
	m.mu.Lock()
	if m.running[credentialID] {
		m.mu.Unlock()
		return // already queued/checking this credential
	}
	m.running[credentialID] = true
	m.mu.Unlock()

	go func() {
		defer func() {
			m.mu.Lock()
			delete(m.running, credentialID)
			m.mu.Unlock()
		}()
		cred, err := m.store.GetCredential(credentialID)
		if err != nil {
			log.Warn("mfa check: credential not found", "id", credentialID, "err", err)
			return
		}
		// Create the pending row up front so the UI reflects the queued check and
		// starts polling, even while this goroutine waits for a concurrency slot.
		checkID, err := m.store.CreateMFACheck(credentialID, cred.CampaignID)
		if err != nil {
			log.Warn("mfa check: could not create check row", "id", credentialID, "err", err)
			return
		}
		// Bound concurrency; honour shutdown while waiting for a slot.
		if !m.acquire() {
			_ = m.store.FinishMFACheck(checkID, spraydb.MFAFailed, false, false, false, "", "server shutting down")
			return
		}
		defer m.release()
		_ = m.orch.CheckCredentialMFA(m.ctx, credentialID, checkID)
	}()
}

var errAborted = errors.New("aborted by user")

// applyEnvFlags fills every web flag that was NOT given on the command line
// from a SHADOWSPRAY_<FLAG> environment variable: the flag name is upper-cased
// with dashes turned into underscores (--no-tls reads SHADOWSPRAY_NO_TLS, --port
// reads SHADOWSPRAY_PORT, --bind reads SHADOWSPRAY_BIND). Command-line flags take
// precedence; an empty variable is treated as unset. Enabled by --env.
func applyEnvFlags(cmd *cobra.Command) error {
	const prefix = "SHADOWSPRAY_"
	var errs []string
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Changed || f.Name == "env" || f.Name == "help" {
			return
		}
		val, ok := os.LookupEnv(prefix + strings.ReplaceAll(strings.ToUpper(f.Name), "-", "_"))
		if !ok || val == "" {
			return
		}
		if err := cmd.Flags().Set(f.Name, val); err != nil {
			errs = append(errs, fmt.Sprintf("%s%s (--%s): %v",
				prefix, strings.ReplaceAll(strings.ToUpper(f.Name), "-", "_"), f.Name, err))
		}
	})
	if len(errs) > 0 {
		return fmt.Errorf("invalid environment value(s): %s", strings.Join(errs, "; "))
	}
	return nil
}

// confirmPlaintext warns that --no-tls drops the browser from AES-GCM down to
// the obfuscated channel (or to cleartext with --allow-cleartext) and asks the
// operator to confirm ([y/N], default no).
func confirmPlaintext() error {
	w := os.Stderr
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  \033[31m!! WARNING: --no-tls\033[0m")
	fmt.Fprintln(w, "  Without TLS the browser does not expose WebCrypto outside localhost, so the")
	fmt.Fprintln(w, "  \033[1mpayload encryption of the /api channel (ECDH + AES-256-GCM) is NOT available.\033[0m")
	if webOpts.AllowCleartext {
		fmt.Fprintln(w, "  With --allow-cleartext the channel falls back to CLEAR TEXT: logins, passwords,")
		fmt.Fprintln(w, "  file names and file contents travel in the clear and can be read or altered by")
		fmt.Fprintln(w, "  anyone on the path (a proxy, IDS/IPS or endpoint agent sees everything).")
	} else {
		fmt.Fprintln(w, "  The channel falls back to OBFUSCATION (keystream XOR) — this is NOT encryption:")
		fmt.Fprintln(w, "  it only keeps payloads out of cleartext against passive inspection and log")
		fmt.Fprintln(w, "  capture. It does NOT protect against an active man-in-the-middle, who without")
		fmt.Fprintln(w, "  TLS can rewrite the delivered code. Non-browser clients still use AES-GCM.")
	}
	fmt.Fprintln(w)
	if webOpts.AssumeYes {
		log.Warn("tls disabled (--no-tls --yes)", "cleartext", webOpts.AllowCleartext)
		return nil
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("refusing to start without encryption: no terminal to confirm (use --yes to accept)")
	}
	fmt.Fprint(w, "  Do you want to continue? [y/N] ")
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes", "s", "sim":
		fmt.Fprintln(w)
		log.Warn("tls disabled by the operator", "cleartext", webOpts.AllowCleartext)
		return nil
	}
	return errAborted
}

func printBanner(root string, https bool, genUser, genPass string, users []string) {
	scheme := "http"
	if https {
		scheme = "https"
	}
	port := strconv.Itoa(webOpts.Port)
	var urls []string
	ip := net.ParseIP(webOpts.Bind)
	if ip != nil && ip.IsUnspecified() {
		for _, h := range tlsutil.LocalHosts() {
			if a := net.ParseIP(h); a != nil && a.To4() != nil {
				urls = append(urls, scheme+"://"+net.JoinHostPort(h, port)+"/")
			}
		}
	} else {
		urls = append(urls, scheme+"://"+net.JoinHostPort(webOpts.Bind, port)+"/")
	}

	fmt.Println()
	fmt.Printf("  \033[36mdata dir\033[0m  %s\n", root)
	if webOpts.ReadOnly {
		fmt.Printf("  \033[33mread-only mode\033[0m\n")
	}
	for _, u := range urls {
		fmt.Printf("  \033[32mURL\033[0m       \033[1m%s\033[0m\n", u)
	}
	fmt.Println()
	switch {
	case webOpts.NoAuth:
		fmt.Printf("  \033[33mauthentication disabled (--no-auth)\033[0m\n")
	case genUser != "":
		fmt.Printf("  \033[32muser\033[0m      %s\n", genUser)
		fmt.Printf("  \033[32mpass\033[0m      %s   \033[90m(generated now, shown only once)\033[0m\n", genPass)
	default:
		fmt.Printf("  \033[32musers\033[0m     %d configured (shadowspray add-user to manage)\n", len(users))
	}
	fmt.Println()
	if https {
		fmt.Printf("  \033[90mtransport: ECDH P-256 + AES-256-GCM, one key per session\033[0m\n")
	}
	fmt.Printf("  \033[90mfront-end: %d embedded files served from memory\033[0m\n", assets.Count())
	if !webOpts.NoAuth {
		fmt.Printf("  \033[90msessions: valid for %s after login, kept across restarts\033[0m\n",
			(time.Duration(webOpts.SessionTTL) * time.Second).String())
	}
	if https {
		fmt.Printf("  \033[90mhttps: a self-signed certificate triggers a one-time browser warning\033[0m\n")
	} else if webOpts.AllowCleartext {
		fmt.Printf("  \033[31mWARNING: TLS disabled (--no-tls --allow-cleartext): the browser channel is\033[0m\n")
		fmt.Printf("  \033[31m         CLEAR TEXT. Credentials, file names and contents are readable.\033[0m\n")
	} else {
		fmt.Printf("  \033[33mtransport: TLS disabled (--no-tls); browser falls back to obfuscation\033[0m\n")
		fmt.Printf("  \033[90m           (keystream XOR, not encryption; no protection against active MITM)\033[0m\n")
	}
	fmt.Printf("  \033[90mpress Ctrl+C to stop\033[0m\n\n")
}

func init() {
	rootCmd.AddCommand(webCmd)
	f := webCmd.Flags()
	f.StringVarP(&webOpts.Bind, "bind", "b", "127.0.0.1", "Bind address (0.0.0.0 for all interfaces)")
	f.IntVarP(&webOpts.Port, "port", "p", 8443, "TCP port")
	f.BoolVar(&webOpts.NoTLS, "no-tls", false, "Serve plain http://; the browser channel falls back to obfuscation (asks for confirmation)")
	f.BoolVar(&webOpts.AllowCleartext, "allow-cleartext", false, "With --no-tls, also offer the raw cleartext channel (no obfuscation)")
	f.BoolVarP(&webOpts.AssumeYes, "yes", "y", false, "Do not ask for confirmation (with --no-tls)")
	f.BoolVar(&webOpts.NoAuth, "no-auth", false, "Disable authentication (dangerous)")
	f.BoolVar(&webOpts.ReadOnly, "readonly", false, "Serve read-only for every user")
	f.StringVar(&webOpts.Title, "title", "ShadowSpray", "Title shown in the UI")
	f.StringVar(&webOpts.AuditLog, "audit-log", "", "Also write audit events (access, login, API actions) as JSON lines to this file")
	f.StringSliceVar(&webOpts.Trusted, "trusted-proxy", nil, "IP/CIDR of a reverse proxy whose X-Forwarded-For / X-Real-IP is trusted (repeatable)")
	f.IntVar(&webOpts.SessionTTL, "session-ttl", 12*3600, "Session lifetime in seconds after login (default 12h); sessions are kept in <data-dir>/shadowspray.db")
	f.BoolVar(&webOpts.Env, "env", false, "Read any flag not given on the command line from SHADOWSPRAY_<FLAG> env vars (e.g. SHADOWSPRAY_BIND, SHADOWSPRAY_PORT, SHADOWSPRAY_NO_TLS)")
}
