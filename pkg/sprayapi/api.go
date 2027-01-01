// Package sprayapi is the ShadowSpray action dispatcher: it maps decrypted JSON
// actions (over the server's encrypted channel) to the spraydb store and the
// orchestrator. It satisfies api.Dispatcher so the generic server can route to
// it. Docker-dependent actions (start campaign, check host) are injected as
// callbacks so this package stays testable without a daemon.
package sprayapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"strings"
	"time"

	"github.com/helviojunior/shadowspray/internal/version"
	"github.com/helviojunior/shadowspray/pkg/api"
	"github.com/helviojunior/shadowspray/pkg/log"
	"github.com/helviojunior/shadowspray/pkg/prepare"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
	"github.com/helviojunior/shadowspray/pkg/wordlist"
	"github.com/helviojunior/shadowspray/pkg/xlsx"
)

// API is the ShadowSpray dispatcher.
type API struct {
	Store *spraydb.Store
	Title string
	Auth  bool

	// StartCampaign launches a campaign in the background (wired to the
	// orchestrator by cmd/web). CancelCampaign requests cancellation.
	StartCampaign  func(campaignID int64)
	CancelCampaign func(campaignID int64)
	// CheckHost triggers a host health check (wired to hostmgr).
	CheckHost func(guid string)
	// HostImages lists the shadowspray/* images on a host.
	HostImages func(guid string) (any, error)
	// HostBuild (re)builds the versioned image on a host (async).
	HostBuild func(guid string, removeOld bool)
	// HostBuildStatus returns the current build state for a host.
	HostBuildStatus func(guid string) any
	// HostRemoveImage removes one image (by tag) from a host.
	HostRemoveImage func(guid, image string) error
	// HostTest runs the smoke-test image on a host and returns the console output.
	HostTest func(guid string) (any, error)
	// Wordlists manages uploaded/downloaded wordlist files (optional).
	Wordlists *wordlist.Manager
	// TestWebhook sends a sample event through a webhook and returns the result
	// (wired to the webhook engine).
	TestWebhook func(w *spraydb.Webhook) any
	// UploadBranding saves a logo/favicon file and returns its served URL.
	UploadBranding func(kind, filename string, content []byte) (string, error)
	// CheckMFA queues an O365 MFA gap-matrix check for a credential (async; wired
	// to the orchestrator/mfaManager by cmd/web).
	CheckMFA func(credentialID int64)
	// CheckMFAAll queues MFA gap-matrix checks for every not-yet-verified
	// credential, using the chosen pool's Simultaneous value as the concurrency
	// limit. Returns how many checks were queued.
	CheckMFAAll func(poolID int64) (int, error)
}

// Branding setting keys.
const (
	keyLogoURL      = "branding.logo_url"
	keyFaviconURL   = "branding.favicon_url"
	keyLogoAlign    = "branding.logo_align"
	keySidebarColor = "branding.sidebar_active_color"
)

// maskWebhook blanks secret header values before returning a webhook to the UI.
func maskWebhook(w *spraydb.Webhook) {
	for i := range w.Headers {
		if w.Headers[i].Secret {
			w.Headers[i].Value = ""
		}
	}
}

// req is the union of accepted request fields (per-action subset used).
type req struct {
	GUID     string `json:"guid"`
	ID       int64  `json:"id"`
	Campaign int64  `json:"campaign"`
	Job      int64  `json:"job"`
	After    int64  `json:"after"`
	Running  bool   `json:"running"`
	Limit    int    `json:"limit"`
	Offset   int    `json:"offset"`
	Search   string `json:"search"`
	// IncludeFalsePositive: on the credentials export, keep false positives (the UI
	// sends the inverse of its "hide false positives" toggle). Default false keeps
	// the historical behaviour of excluding them.
	IncludeFalsePositive bool     `json:"include_false_positive"`
	Status               string   `json:"status"`
	Statuses             []string `json:"statuses"`
	HasPassword          bool     `json:"has_password"`   // tried_list/export: only rows with a password
	OnlyValid            bool     `json:"only_valid"`     // tried_list/export: only users a credential was obtained for
	FalsePositive        bool     `json:"false_positive"` // cred_set_false_positive: new flag value
	HideFinished         bool     `json:"hide_finished"`  // job_list: exclude terminal jobs (default active view)
	Format               string   `json:"format"`         // export format: "xlsx" (default) | "csv"
	Instance             string   `json:"instance"`
	Provider             string   `json:"provider"`
	Key                  string   `json:"key"`
	Value                string   `json:"value"`

	// campaign create
	Name        string   `json:"name"`
	Mode        string   `json:"mode"`
	Domain      string   `json:"domain"`
	ForceDomain bool     `json:"force_domain"`
	Sprayer     string   `json:"sprayer"`
	Method      string   `json:"method"`
	Profile     string   `json:"profile"`
	PoolID      int64    `json:"pool_id"`
	MaxTries    int      `json:"max_tries"`
	MinLines    int      `json:"min_lines"`
	MaxLines    int      `json:"max_lines"`
	LineFmt     string   `json:"line_fmt"`
	Users       []string `json:"users"`
	Passwords   []string `json:"passwords"`
	Creds       []string `json:"creds"`
	// wordlist references (GUIDs) — campaign targets come from uploaded wordlists.
	// The plural arrays are the current form (one or more per field, filtered by
	// mode); the singular fields remain for backward compatibility.
	UserWordlist   string   `json:"user_wordlist"`
	PassWordlist   string   `json:"pass_wordlist"`
	CredsWordlist  string   `json:"creds_wordlist"`
	UserWordlists  []string `json:"user_wordlists"`
	PassWordlists  []string `json:"pass_wordlists"`
	CredsWordlists []string `json:"creds_wordlists"`

	// clients / recon
	Domains                []string `json:"domains"`
	ClientGUID             string   `json:"client_guid"`
	MFALegacyAuthoritative bool     `json:"mfa_legacy_authoritative"`

	// host create
	HostName  string `json:"host_name"`
	Kind      string `json:"kind"`
	Endpoint  string `json:"endpoint"`
	TLSCA     string `json:"tls_ca"`
	TLSCert   string `json:"tls_cert"`
	TLSKey    string `json:"tls_key"`
	Enabled   bool   `json:"enabled"`
	RemoveOld bool   `json:"remove_old"`
	Image     string `json:"image"`

	// pool create
	PoolName      string `json:"pool_name"`
	Simultaneous  int    `json:"simultaneous"`
	DelayMin      int    `json:"delay_min_ms"`
	DelayMax      int    `json:"delay_max_ms"`
	UseTor        bool   `json:"use_tor"`
	Proxy         string `json:"proxy"`
	IncludeHosts  string `json:"include_hosts"`
	ExcludeHosts  string `json:"exclude_hosts"`
	SprayMinLines int    `json:"spray_min_lines"`
	SprayMaxLines int    `json:"spray_max_lines"`
	EnumMinLines  int    `json:"enum_min_lines"`
	EnumMaxLines  int    `json:"enum_max_lines"`

	// wordlist create
	WordlistName string `json:"wordlist_name"`
	WordlistKind string `json:"wordlist_kind"`
	Source       string `json:"source"`
	Content      string `json:"content"`

	// branding upload (Kind is shared with the host-kind field above:
	// "logo" | "favicon")
	FileName string `json:"file_name"`
	Data     string `json:"data"` // base64 image bytes

	// webhook create/test (Method is shared with the sprayer-method field above)
	WebhookName  string                  `json:"webhook_name"`
	Event        string                  `json:"event"`
	URL          string                  `json:"url"`
	ContentType  string                  `json:"content_type"`
	BodyTemplate string                  `json:"body_template"`
	Recipients   []string                `json:"recipients"`
	Headers      []spraydb.WebhookHeader `json:"headers"`
}

func badReq(msg string) *api.Error   { return &api.Error{Msg: msg, Status: 400} }
func notFound(msg string) *api.Error { return &api.Error{Msg: msg, Status: 404} }

// Dispatch routes an action.
func (a *API) Dispatch(action string, raw []byte, c api.Caller) (any, error) {
	var p req
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, badReq("Malformed request")
		}
	}
	switch action {
	case "info":
		return map[string]any{"username": c.Username, "title": a.Title, "version": version.Version, "auth": a.Auth}, nil

	case "dashboard_stats":
		camps, err := a.Store.ListCampaigns()
		if err != nil {
			return nil, err
		}
		running := 0
		for _, c := range camps {
			if c.Status == spraydb.CampaignRunning {
				running++
			}
		}
		jobStats, _ := a.Store.GlobalJobStats()
		creds, _ := a.Store.ListCredentials(0)
		hosts, _ := a.Store.ListDockerHosts(false)
		healthy := 0
		for _, h := range hosts {
			if h.Status == spraydb.HostHealthy {
				healthy++
			}
		}
		byDay, _ := a.Store.CredentialsByDay(14)
		existentByDay, _ := a.Store.ExistentUsersByDay(14)
		existentTotal, _ := a.Store.ExistentUsersTotal()
		triedTotal, _ := a.Store.TriedUsersTotal()
		return map[string]any{
			"campaigns":       len(camps),
			"running":         running,
			"jobs_by_status":  jobStats,
			"credentials":     len(creds),
			"existent_users":  existentTotal,
			"tried_users":     triedTotal,
			"hosts_healthy":   healthy,
			"hosts_total":     len(hosts),
			"creds_by_day":    byDay,
			"existent_by_day": existentByDay,
		}, nil

	// --- clients ---
	case "client_list":
		return a.Store.ListClients()
	case "client_get":
		c, err := a.Store.GetClientByGUID(p.GUID)
		if err != nil {
			return nil, notFound("client not found")
		}
		return c, nil
	case "client_create":
		if p.Name == "" {
			return nil, badReq("nome é obrigatório")
		}
		c := &spraydb.Client{Name: p.Name, Domains: cleanDomains(p.Domains), MFALegacyAuthoritative: p.MFALegacyAuthoritative}
		if err := a.Store.CreateClient(c); err != nil {
			return nil, err
		}
		return c, nil
	case "client_update":
		c, err := a.Store.GetClientByGUID(p.GUID)
		if err != nil {
			return nil, notFound("client not found")
		}
		c.Name, c.Domains = p.Name, cleanDomains(p.Domains)
		c.MFALegacyAuthoritative = p.MFALegacyAuthoritative
		if err := a.Store.UpdateClient(c); err != nil {
			return nil, err
		}
		return c, nil
	case "client_delete":
		return map[string]any{"ok": true}, a.Store.DeleteClient(p.GUID)

	// --- recon (per client) ---
	case "recon_start":
		return a.reconStart(&p)
	case "recon_list":
		client, err := a.Store.GetClientByGUID(p.GUID)
		if err != nil {
			return nil, notFound("client not found")
		}
		runs, err := a.Store.ListCampaignsByClient(client.ID, spraydb.ModeTenantRecon)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(runs))
		for _, r := range runs {
			stats, _ := a.Store.JobStats(r.ID)
			out = append(out, map[string]any{"run": r, "stats": stats})
		}
		return out, nil

	// --- campaigns ---
	case "campaign_list":
		return a.Store.ListCampaigns()
	case "campaign_get":
		camp, err := a.Store.GetCampaignByGUID(p.GUID)
		if err != nil {
			return nil, notFound("campaign not found")
		}
		stats, _ := a.Store.JobStats(camp.ID)
		return map[string]any{"campaign": camp, "stats": stats}, nil
	case "campaign_create":
		return a.createCampaign(&p)
	case "campaign_verify":
		return a.verifyCampaign(&p)
	case "campaign_delete":
		camp, err := a.Store.GetCampaignByGUID(p.GUID)
		if err != nil {
			return nil, notFound("campaign not found")
		}
		st, _ := a.Store.CampaignStatus(camp.ID)
		if st == spraydb.CampaignRunning {
			return nil, badReq("pause or cancel the campaign before deleting it")
		}
		// A campaign that already executed (anything past draft) is soft-deleted
		// so its results/history are preserved; a pristine draft is hard-deleted.
		if st == spraydb.CampaignDraft {
			if err := a.Store.DeleteCampaign(camp.ID); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "soft": false}, nil
		}
		if err := a.Store.SoftDeleteCampaign(camp.ID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "soft": true}, nil
	case "campaign_start":
		return a.startCampaign(&p)
	case "campaign_cancel":
		return a.cancelCampaign(&p)
	case "campaign_pause":
		camp, err := a.Store.GetCampaignByGUID(p.GUID)
		if err != nil {
			return nil, notFound("campaign not found")
		}
		// Cooperative soft-stop: workers drain and leave pending jobs queued.
		if err := a.Store.SetCampaignStatus(camp.ID, spraydb.CampaignPaused); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	case "campaign_rename":
		camp, err := a.Store.GetCampaignByGUID(p.GUID)
		if err != nil {
			return nil, notFound("campaign not found")
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			return nil, badReq("campaign name is required")
		}
		if err := a.Store.RenameCampaign(camp.ID, name); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "name": name}, nil
	case "campaign_set_pool":
		camp, err := a.Store.GetCampaignByGUID(p.GUID)
		if err != nil {
			return nil, notFound("campaign not found")
		}
		// The pool only takes effect at (re)start, so only allow changing it on a
		// campaign that is not currently running: a paused one (resume onto a new
		// pool) or a draft (not started yet).
		st, _ := a.Store.CampaignStatus(camp.ID)
		if st != spraydb.CampaignPaused && st != spraydb.CampaignDraft {
			return nil, badReq("the pool can only be changed while the campaign is paused or a draft")
		}
		if p.PoolID == 0 {
			return nil, badReq("select a pool")
		}
		if _, err := a.Store.GetSprayPool(p.PoolID); err != nil {
			return nil, badReq("pool not found")
		}
		if err := a.Store.SetCampaignPool(camp.ID, p.PoolID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "pool_id": p.PoolID}, nil

	// --- jobs ---
	case "job_list":
		var statuses []string
		if p.Status != "" {
			statuses = strings.Split(p.Status, ",")
		}
		// Paginated (infinite-scroll) path when a limit is given; otherwise return
		// every matching job (used by the per-campaign view).
		if p.Limit > 0 {
			return a.Store.ListJobsPage(p.Campaign, statuses, p.HideFinished, p.Limit, p.Offset)
		}
		return a.Store.ListJobs(p.Campaign, statuses...)
	case "job_stats":
		// Real counts by status (for the Jobs cards), independent of what the
		// paginated table has loaded. Global when campaign is 0.
		if p.Campaign != 0 {
			return a.Store.JobStats(p.Campaign)
		}
		return a.Store.GlobalJobStats()
	case "job_get":
		j, err := a.Store.GetJob(p.ID)
		if err != nil {
			return nil, notFound("job not found")
		}
		return j, nil
	case "job_retry":
		j, err := a.Store.GetJob(p.ID)
		if err != nil {
			return nil, notFound("job not found")
		}
		if j.Status != spraydb.JobFailed && j.Status != spraydb.JobCancelled {
			return nil, badReq("only failed/cancelled jobs can be retried")
		}
		if err := a.Store.RequeueJob(p.ID); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil

	// --- results ---
	case "cred_list":
		creds, err := a.Store.ListCredentialsSearch(p.Campaign, p.Search)
		if err != nil {
			return nil, err
		}
		a.Store.FillMFAStatus(creds) // attach each credential's latest MFA-check status
		return creds, nil
	case "cred_check_mfa":
		if p.ID == 0 {
			return nil, badReq("id required")
		}
		if _, err := a.Store.GetCredential(p.ID); err != nil {
			return nil, notFound("credential not found")
		}
		if a.CheckMFA == nil {
			return nil, badReq("MFA check is not available")
		}
		a.CheckMFA(p.ID) // async; the UI polls cred_list for the status
		return map[string]any{"ok": true, "queued": true}, nil
	case "cred_check_mfa_all":
		if a.CheckMFAAll == nil {
			return nil, badReq("MFA check is not available")
		}
		if p.PoolID == 0 {
			return nil, badReq("select a pool")
		}
		if _, err := a.Store.GetSprayPool(p.PoolID); err != nil {
			return nil, badReq("pool not found")
		}
		n, err := a.CheckMFAAll(p.PoolID) // async; the UI polls cred_list for status
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "queued": n}, nil
	case "cred_set_false_positive":
		if p.ID == 0 {
			return nil, badReq("id required")
		}
		if err := a.Store.SetCredentialFalsePositive(p.ID, p.FalsePositive); err != nil {
			return nil, err
		}
		// Only this credential's own e-mail can change, so reconcile just that one
		// row — a full rebuild here scanned the whole roster and took ~13s on large
		// tenants. Fall back to a full reconcile only if the lookup fails.
		if c, gerr := a.Store.GetCredential(p.ID); gerr == nil {
			_ = a.Store.ReconcileEmailStatusForUser(c.Domain, c.Username)
		} else {
			_, _ = a.Store.ReconcileEmailStatus()
		}
		return map[string]any{"ok": true}, nil
	case "tried_list":
		return a.Store.ListTriedLogins(spraydb.TriedFilter{CampaignID: p.Campaign, Status: p.Status, Statuses: p.Statuses, Search: p.Search, HasPassword: p.HasPassword, OnlyValid: p.OnlyValid, Limit: p.Limit, Offset: p.Offset})
	case "email_status_list":
		return a.Store.ListEmailStatus(spraydb.EmailStatusFilter{CampaignID: p.Campaign, Status: p.Status, Statuses: p.Statuses, Search: p.Search, OnlyValid: p.OnlyValid, Limit: p.Limit, Offset: p.Offset})
	case "email_status_reconcile":
		n, err := a.Store.ReconcileEmailStatus()
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "count": n}, nil
	case "email_status_export":
		return a.exportEmailStatus(&p)
	case "tenant_list":
		return a.Store.ListTenantInfo()
	case "utilization":
		return a.Store.Utilization(p.Campaign)
	case "export_valid":
		return a.exportValid(&p)
	case "export_tried":
		return a.exportTried(&p)
	case "export_utilization":
		return a.exportUtilization(&p)

	// --- console (Jenkins-style) ---
	case "console_tail":
		return a.Store.TailJobLog(p.Job, p.After, p.Limit)
	case "console_global":
		return a.Store.GlobalTail(p.After, p.Running, p.Campaign, p.Limit)
	case "console_instances":
		return a.Store.RunningInstancesInfo()
	case "console_instance":
		// Full console output of a single Docker instance (the "view full log").
		return a.Store.InstanceTail(p.Instance, p.After, p.Limit)

	// --- application logs (Auditoria -> Logs) ---
	case "logs_tail":
		limit := p.Limit
		if limit <= 0 {
			limit = 1000
		}
		return map[string]any{"entries": log.Tail(p.After, limit)}, nil
	case "logs_clear":
		log.ClearCapture()
		return map[string]any{"ok": true}, nil

	// --- audit ---
	case "audit_list":
		return a.Store.ListExternalCalls(spraydb.ExternalCallFilter{InstanceID: p.Instance, CampaignID: p.Campaign, JobID: p.Job, Provider: p.Provider, Limit: p.Limit, Offset: p.Offset})
	case "audit_instances":
		return a.Store.DistinctInstances()

	// --- docker hosts ---
	case "host_list":
		return a.Store.ListDockerHosts(false)
	case "host_create":
		h := &spraydb.DockerHost{Name: p.HostName, Kind: orDefault(p.Kind, spraydb.HostLocal), Endpoint: p.Endpoint, TLSCA: p.TLSCA, TLSCert: p.TLSCert, TLSKey: p.TLSKey, Enabled: p.Enabled}
		if err := a.Store.CreateDockerHost(h); err != nil {
			return nil, err
		}
		return h, nil
	case "host_get":
		h, err := a.Store.GetDockerHostByGUID(p.GUID)
		if err != nil {
			return nil, notFound("host not found")
		}
		return h, nil
	case "host_update":
		h, err := a.Store.GetDockerHostByGUID(p.GUID)
		if err != nil {
			return nil, notFound("host not found")
		}
		h.Name, h.Kind, h.Endpoint = p.HostName, orDefault(p.Kind, h.Kind), p.Endpoint
		h.TLSCA, h.TLSCert, h.TLSKey, h.Enabled = p.TLSCA, p.TLSCert, p.TLSKey, p.Enabled
		if err := a.Store.UpdateDockerHost(h); err != nil {
			return nil, err
		}
		return h, nil
	case "host_delete":
		return map[string]any{"ok": true}, a.Store.DeleteDockerHost(p.GUID)
	case "host_check":
		if a.CheckHost != nil {
			go a.CheckHost(p.GUID)
		}
		return map[string]any{"ok": true}, nil
	case "host_images":
		if a.HostImages == nil {
			return nil, badReq("docker images not available")
		}
		return a.HostImages(p.GUID)
	case "host_build":
		if a.HostBuild == nil {
			return nil, badReq("image build not available")
		}
		go a.HostBuild(p.GUID, p.RemoveOld)
		return map[string]any{"ok": true, "building": true}, nil
	case "host_build_status":
		if a.HostBuildStatus == nil {
			return nil, badReq("build status not available")
		}
		return a.HostBuildStatus(p.GUID), nil
	case "host_remove_image":
		if a.HostRemoveImage == nil {
			return nil, badReq("image removal not available")
		}
		return map[string]any{"ok": true}, a.HostRemoveImage(p.GUID, p.Image)
	case "host_test":
		if a.HostTest == nil {
			return nil, badReq("image test not available")
		}
		return a.HostTest(p.GUID)

	// --- pools ---
	case "pool_list":
		return a.Store.ListSprayPools()
	case "pool_create":
		pool := &spraydb.SprayPool{Name: p.PoolName, Simultaneous: p.Simultaneous, DelayMinMS: p.DelayMin, DelayMaxMS: p.DelayMax, UseTor: p.UseTor, Proxy: p.Proxy, IncludeHosts: p.IncludeHosts, ExcludeHosts: p.ExcludeHosts, SprayMinLines: p.SprayMinLines, SprayMaxLines: p.SprayMaxLines, EnumMinLines: p.EnumMinLines, EnumMaxLines: p.EnumMaxLines}
		if err := a.Store.CreateSprayPool(pool); err != nil {
			return nil, err
		}
		return pool, nil
	case "pool_get":
		pool, err := a.Store.GetSprayPoolByGUID(p.GUID)
		if err != nil {
			return nil, notFound("pool not found")
		}
		return pool, nil
	case "pool_update":
		pool, err := a.Store.GetSprayPoolByGUID(p.GUID)
		if err != nil {
			return nil, notFound("pool not found")
		}
		pool.Name, pool.Simultaneous = p.PoolName, p.Simultaneous
		pool.DelayMinMS, pool.DelayMaxMS, pool.UseTor, pool.Proxy = p.DelayMin, p.DelayMax, p.UseTor, p.Proxy
		pool.IncludeHosts, pool.ExcludeHosts = p.IncludeHosts, p.ExcludeHosts
		pool.SprayMinLines, pool.SprayMaxLines = p.SprayMinLines, p.SprayMaxLines
		pool.EnumMinLines, pool.EnumMaxLines = p.EnumMinLines, p.EnumMaxLines
		if err := a.Store.UpdateSprayPool(pool); err != nil {
			return nil, err
		}
		return pool, nil
	case "pool_delete":
		return map[string]any{"ok": true}, a.Store.DeleteSprayPool(p.GUID)

	// --- wordlists (Resources) ---
	case "wordlist_list":
		if a.Wordlists == nil {
			return nil, badReq("wordlists not available")
		}
		return a.Store.ListWordlists()
	case "wordlist_create":
		if a.Wordlists == nil {
			return nil, badReq("wordlists not available")
		}
		kind := p.WordlistKind
		if kind != spraydb.WordlistPasswords && kind != spraydb.WordlistCreds {
			kind = spraydb.WordlistUsers
		}
		if p.Source == spraydb.WordlistURL {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			w, err := a.Wordlists.CreateFromURL(ctx, p.WordlistName, kind, p.URL)
			if err != nil {
				return nil, badReq(err.Error())
			}
			return w, nil
		}
		w, err := a.Wordlists.CreateFromContent(p.WordlistName, kind, []byte(p.Content))
		if err != nil {
			return nil, badReq(err.Error())
		}
		return w, nil
	case "wordlist_get":
		if a.Wordlists == nil {
			return nil, badReq("wordlists not available")
		}
		content, w, err := a.Wordlists.Content(p.GUID)
		if err != nil {
			return nil, notFound("wordlist not found")
		}
		return map[string]any{
			"guid": w.GUID, "name": w.Name, "kind": w.Kind, "source": w.Source,
			"url": w.URL, "lines": w.Lines, "size": w.Size,
			"content": string(content),
		}, nil
	case "wordlist_update":
		if a.Wordlists == nil {
			return nil, badReq("wordlists not available")
		}
		w, err := a.Wordlists.UpdateContent(p.GUID, []byte(p.Content))
		if err != nil {
			return nil, badReq(err.Error())
		}
		return w, nil
	case "wordlist_delete":
		if a.Wordlists == nil {
			return nil, badReq("wordlists not available")
		}
		return map[string]any{"ok": true}, a.Wordlists.Delete(p.GUID)

	// --- webhooks ---
	case "webhook_list":
		hooks, err := a.Store.ListWebhooks()
		if err != nil {
			return nil, err
		}
		for _, w := range hooks {
			maskWebhook(w)
		}
		return hooks, nil
	case "webhook_create":
		w := &spraydb.Webhook{
			Name: p.WebhookName, Enabled: p.Enabled, Event: p.Event, URL: p.URL,
			Method: p.Method, ContentType: p.ContentType, BodyTemplate: p.BodyTemplate,
			Recipients: p.Recipients, Headers: p.Headers,
		}
		if w.Name == "" || w.URL == "" {
			return nil, badReq("webhook name and url are required")
		}
		if err := a.Store.CreateWebhook(w); err != nil {
			return nil, err
		}
		maskWebhook(w)
		return w, nil
	case "webhook_get":
		w, err := a.Store.GetWebhookByGUID(p.GUID)
		if err != nil {
			return nil, notFound("webhook not found")
		}
		maskWebhook(w)
		return w, nil
	case "webhook_update":
		cur, err := a.Store.GetWebhookByGUID(p.GUID)
		if err != nil {
			return nil, notFound("webhook not found")
		}
		// Preserve secret header values the UI never re-showed (incoming blank).
		oldSecret := map[string]string{}
		for _, h := range cur.Headers {
			if h.Secret {
				oldSecret[h.Key] = h.Value
			}
		}
		headers := p.Headers
		for i := range headers {
			if headers[i].Secret && headers[i].Value == "" {
				headers[i].Value = oldSecret[headers[i].Key]
			}
		}
		cur.Name, cur.Enabled, cur.Event, cur.URL = p.WebhookName, p.Enabled, p.Event, p.URL
		cur.Method, cur.ContentType, cur.BodyTemplate = p.Method, p.ContentType, p.BodyTemplate
		cur.Recipients, cur.Headers = p.Recipients, headers
		if err := a.Store.UpdateWebhook(cur); err != nil {
			return nil, err
		}
		maskWebhook(cur)
		return cur, nil
	case "webhook_delete":
		return map[string]any{"ok": true}, a.Store.DeleteWebhook(p.GUID)
	case "webhook_test":
		if a.TestWebhook == nil {
			return nil, badReq("webhook testing not available")
		}
		w, err := a.Store.GetWebhookByGUID(p.GUID)
		if err != nil {
			return nil, notFound("webhook not found")
		}
		return a.TestWebhook(w), nil

	// --- settings ---
	case "settings_get":
		v, ok, err := a.Store.GetSetting(p.Key)
		if err != nil {
			return nil, err
		}
		if v == "" {
			v = spraydb.ConfigDefault(p.Key) // built-in default when unset
		}
		return map[string]any{"key": p.Key, "value": v, "present": ok}, nil
	case "settings_set":
		if err := a.Store.SetSetting(p.Key, p.Value); err != nil {
			return nil, err
		}
		a.Store.LoadGateFromSettings() // apply anti-lockout changes immediately
		return map[string]any{"ok": true}, nil

	// --- branding (appearance) ---
	case "branding_get":
		get := func(k string) string { v, _, _ := a.Store.GetSetting(k); return v }
		return map[string]any{
			"logo_url":             get(keyLogoURL),
			"favicon_url":          get(keyFaviconURL),
			"logo_align":           orDefault(get(keyLogoAlign), "center"),
			"sidebar_active_color": orDefault(get(keySidebarColor), "#34d399"),
		}, nil
	case "branding_upload":
		if a.UploadBranding == nil {
			return nil, badReq("uploads not available")
		}
		raw, err := base64.StdEncoding.DecodeString(p.Data)
		if err != nil {
			return nil, badReq("invalid image data")
		}
		url, err := a.UploadBranding(p.Kind, p.FileName, raw)
		if err != nil {
			return nil, badReq(err.Error())
		}
		key := keyLogoURL
		if p.Kind == "favicon" {
			key = keyFaviconURL
		}
		_ = a.Store.SetSetting(key, url)
		return map[string]any{"url": url}, nil
	}
	return nil, notFound("Unknown action: " + action)
}

// buildCampaignPrep assembles the (unpersisted) campaign record and the
// prepare.Input (dedup wired) from a create/verify request. needsPrep is false
// for tenant-recon, which produces no spray files. Shared by campaign_create and
// campaign_verify so both see identical targets and dedup.
func (a *API) buildCampaignPrep(p *req) (*spraydb.Campaign, prepare.Input, bool, error) {
	client, err := a.Store.GetClientByGUID(p.ClientGUID)
	if err != nil {
		return nil, prepare.Input{}, false, badReq("selecione um cliente")
	}
	// Lines-per-container come from the campaign's worker pool, split by mode
	// (user enumeration vs password spray). With no explicit pool, the default
	// worker pool is used (and created if it does not exist yet) — there is no
	// implicit pool.
	mode := orDefault(p.Mode, spraydb.ModeSpray)
	pool, err := a.Store.GetSprayPool(p.PoolID)
	if err != nil || p.PoolID == 0 {
		pool, err = a.Store.EnsureDefaultPool()
		if err != nil {
			return nil, prepare.Input{}, false, err
		}
	}
	defMin, defMax := pool.SprayMinLines, pool.SprayMaxLines
	if mode == spraydb.ModeUserEnum {
		defMin, defMax = pool.EnumMinLines, pool.EnumMaxLines
	}
	if defMin <= 0 {
		defMin = 50
	}
	if defMax <= 0 {
		defMax = defMin
	}
	camp := &spraydb.Campaign{
		ClientID: client.ID,
		Name:     p.Name, Mode: mode, Domain: p.Domain,
		Sprayer: orDefault(p.Sprayer, "trevorspray"), Method: p.Method,
		Profile: orDefault(p.Profile, spraydb.ProfileFull), PoolID: pool.ID,
		Status: spraydb.CampaignDraft, LineFmt: orDefault(p.LineFmt, prepare.DefaultLineFmt),
		MinLines: defMin, MaxLines: defMax, MaxTries: orInt(p.MaxTries, 5),
	}
	if camp.Mode == spraydb.ModeTenantRecon {
		return camp, prepare.Input{}, false, nil
	}

	// Targets come from uploaded wordlists (the inline arrays remain as fallback).
	users := append([]string{}, p.Users...)
	passwords := append([]string{}, p.Passwords...)
	creds := append([]string{}, p.Creds...)
	if a.Wordlists != nil {
		for _, g := range append([]string{p.UserWordlist}, p.UserWordlists...) {
			users = append(users, a.wordlistLines(g)...)
		}
		for _, g := range append([]string{p.PassWordlist}, p.PassWordlists...) {
			passwords = append(passwords, a.wordlistLines(g)...)
		}
		for _, g := range append([]string{p.CredsWordlist}, p.CredsWordlists...) {
			creds = append(creds, a.wordlistLines(g)...)
		}
	}

	// Credential stuffing sprays the exact user:password pairs only — the
	// separate user/password dimensions do not apply.
	if camp.Mode == spraydb.ModeCredential {
		users, passwords = nil, nil
	}
	// "All domains" (the "*" sentinel): permute every username across all of the
	// client's domains instead of forcing a single one.
	var allDomains []string
	if p.Domain == spraydb.AllDomains {
		allDomains = cleanDomains(client.Domains)
		if len(allDomains) == 0 {
			return nil, prepare.Input{}, false, badReq("o cliente não possui domínios cadastrados")
		}
	}
	in := prepare.Input{
		Users: users, Passwords: passwords, Creds: creds, Domain: p.Domain,
		Domains:     allDomains,
		ForceDomain: p.ForceDomain,
		MinLines:    camp.MinLines, MaxLines: camp.MaxLines, LineFmt: camp.LineFmt,
		UsersOnly: camp.Mode == spraydb.ModeUserEnum,
	}
	if in.UsersOnly {
		// Skip users already confirmed existent/non-existent by a prior enum with
		// the SAME method. A different enumeration method re-tests the user, so the
		// skip check is scoped to the campaign's normalized method.
		enumMethod := sprayer.NormalizeEnumMethod(camp.Method)
		in.SkipUser = func(email string) (bool, error) {
			return a.Store.HasEnumVerdict(email, enumMethod)
		}
	}
	return camp, in, true, nil
}

// verifyCampaign is a dry run of the preparation: it reports how many targets
// would be tested and how many are dropped by dedup (and why), WITHOUT creating
// a campaign. It backs the "Verificar" button on the new-campaign screen.
func (a *API) verifyCampaign(p *req) (any, error) {
	camp, in, needsPrep, err := a.buildCampaignPrep(p)
	if err != nil {
		return nil, err
	}
	res := map[string]any{"mode": camp.Mode}
	if !needsPrep {
		// Tenant recon: a single target (the domain), no dedup.
		res["total"], res["will_test"] = 1, 1
		return res, nil
	}
	_, st, err := prepare.Generate(in, a.Store.ShouldSkipCombo, nil)
	if err != nil {
		return nil, badReq(err.Error())
	}
	res["will_test"] = st.Written
	if in.UsersOnly {
		// User enumeration: how many users enter the list and how many the dedup
		// removed (already enumerated with this method).
		res["total"] = st.Emails
		res["removed_dedup"] = st.Skipped
	} else {
		// Spray / credential stuffing: break the dropped combos down by reason.
		res["total"] = st.Combos
		res["removed_gate"] = st.SkippedReasons[spraydb.SkipReasonGate]
		res["removed_locked"] = st.SkippedReasons[spraydb.SkipReasonLocked]
		res["already_found"] = st.SkippedReasons[spraydb.SkipReasonFound]
		res["already_tested"] = st.SkippedReasons[spraydb.SkipReasonTried]
	}
	return res, nil
}

func (a *API) createCampaign(p *req) (any, error) {
	if p.Name == "" {
		return nil, badReq("name is required")
	}
	camp, in, needsPrep, err := a.buildCampaignPrep(p)
	if err != nil {
		return nil, err
	}
	// Recon campaigns need no spray files: one job per domain.
	if !needsPrep {
		if err := a.Store.CreateCampaign(camp); err != nil {
			return nil, err
		}
		job := &spraydb.Job{CampaignID: camp.ID, Index: 0, TargetFile: "recon_" + camp.Domain}
		if err := a.Store.CreateJobs([]*spraydb.Job{job}); err != nil {
			return nil, err
		}
		_ = a.Store.SetCampaignTotalJobs(camp.ID, 1)
		return map[string]any{"campaign": camp, "jobs": 1}, nil
	}
	// Generate BEFORE creating the campaign so a run with nothing to test (every
	// target already tried/known) is refused instead of creating an empty draft.
	blocks, st, err := prepare.Generate(in, a.Store.ShouldSkipCombo, nil)
	if err != nil {
		return nil, badReq(err.Error())
	}
	if len(blocks) == 0 {
		if st.Skipped > 0 {
			return nil, badReq("todos os usuários da lista já foram testados — não há nada para executar nesta campanha")
		}
		return nil, badReq("nenhum usuário/credencial para testar")
	}

	if err := a.Store.CreateCampaign(camp); err != nil {
		return nil, err
	}
	jobs := make([]*spraydb.Job, len(blocks))
	for i, b := range blocks {
		jobs[i] = &spraydb.Job{CampaignID: camp.ID, Index: b.Index, TargetFile: b.TargetFile, Content: strings.Join(b.Lines, "\n")}
	}
	if err := a.Store.CreateJobs(jobs); err != nil {
		return nil, err
	}
	_ = a.Store.SetCampaignTotalJobs(camp.ID, len(jobs))
	return map[string]any{"campaign": camp, "jobs": len(jobs), "stats": st}, nil
}

func (a *API) startCampaign(p *req) (any, error) {
	camp, err := a.Store.GetCampaignByGUID(p.GUID)
	if err != nil {
		return nil, notFound("campaign not found")
	}
	if hosts, _ := a.Store.ListDockerHosts(true); len(hosts) == 0 {
		return nil, badReq("nenhum host Docker habilitado — configure um host em Configuração → Docker")
	}
	// Restart: bring failed/cancelled jobs back to pending so there is work.
	requeued, _ := a.Store.RequeueCampaignJobs(camp.ID)
	stats, _ := a.Store.JobStats(camp.ID)
	if stats[spraydb.JobPending] == 0 && stats[spraydb.JobRunning] == 0 {
		return nil, badReq("campanha sem jobs para executar")
	}
	if a.StartCampaign != nil {
		a.StartCampaign(camp.ID)
	}
	return map[string]any{"ok": true, "requeued": requeued}, nil
}

func (a *API) cancelCampaign(p *req) (any, error) {
	camp, err := a.Store.GetCampaignByGUID(p.GUID)
	if err != nil {
		return nil, notFound("campaign not found")
	}
	if a.CancelCampaign != nil {
		a.CancelCampaign(camp.ID)
	}
	_ = a.Store.SetCampaignStatus(camp.ID, spraydb.CampaignCancelled)
	return map[string]any{"ok": true}, nil
}

func emailOf(domain, user string) string {
	if domain == "" {
		return user
	}
	return user + "@" + domain
}

// exportValid builds an .xlsx of the valid credentials found.
func (a *API) exportValid(p *req) (any, error) {
	// Honour the screen's filters: the free-text search and the "hide false
	// positives" toggle (the UI sends include_false_positive = !hide).
	creds, err := a.Store.ListCredentialsSearch(p.Campaign, p.Search)
	if err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(creds))
	for _, c := range creds {
		if c.FalsePositive && !p.IncludeFalsePositive {
			continue // reviewed and judged not a real hit
		}
		isTor := "No"
		if c.IsTor {
			isTor = "Yes"
		}
		rows = append(rows, []string{
			emailOf(c.Domain, c.Username), c.Username, c.Domain, c.Password, c.IP, isTor, c.InstanceID, c.CreatedAt.Format(time.RFC3339),
		})
	}
	return exportResult(p.Format, "shadowspray_valid_credentials", "Valid",
		[]string{"Email", "Username", "Domain", "Password", "IP", "Is Tor", "Instance", "Date"}, rows)
}

// exportTried builds an .xlsx of every password attempt (status/date/ip).
func (a *API) exportTried(p *req) (any, error) {
	tried, err := a.Store.ListTriedLogins(spraydb.TriedFilter{CampaignID: p.Campaign, Status: p.Status, Statuses: p.Statuses, Search: p.Search, HasPassword: p.HasPassword, OnlyValid: p.OnlyValid})
	if err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(tried))
	for _, t := range tried {
		rows = append(rows, []string{
			emailOf(t.Domain, t.Username), t.Username, t.Domain, t.Password, t.Status, t.Method, t.IP, t.CreatedAt.Format(time.RFC3339),
		})
	}
	return exportResult(p.Format, "shadowspray_tried_logins", "Tried",
		[]string{"Email", "Username", "Domain", "Password", "Status", "Method", "IP", "Date"}, rows)
}

// exportEmailStatus builds an .xlsx/.csv of the reconciled per-e-mail roster.
func (a *API) exportEmailStatus(p *req) (any, error) {
	list, err := a.Store.ListEmailStatus(spraydb.EmailStatusFilter{CampaignID: p.Campaign, Status: p.Status, Statuses: p.Statuses, Search: p.Search, OnlyValid: p.OnlyValid})
	if err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(list))
	for _, e := range list {
		rows = append(rows, []string{
			e.Email, e.Username, e.Domain, e.Status, e.Source, e.Method, e.Password, e.IP, e.LastSeen.Format(time.RFC3339),
		})
	}
	return exportResult(p.Format, "shadowspray_email_status", "Emails",
		[]string{"Email", "Username", "Domain", "Status", "Source", "Method", "Password", "IP", "Last Seen"}, rows)
}

// exportUtilization builds an .xlsx/.csv of the per-source-IP usage window.
func (a *API) exportUtilization(p *req) (any, error) {
	us, err := a.Store.Utilization(p.Campaign)
	if err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(us))
	for _, u := range us {
		isTor := "No"
		if u.IsTor {
			isTor = "Yes"
		}
		rows = append(rows, []string{u.SrcIP, u.First.Format(time.RFC3339), u.Last.Format(time.RFC3339), isTor})
	}
	return exportResult(p.Format, "shadowspray_ip_utilization", "Utilization",
		[]string{"Source IP", "First Use", "Last Use", "Is Tor"}, rows)
}

// exportResult builds an xlsx (default) or csv download from the rows.
func exportResult(format, basename, sheet string, headers []string, rows [][]string) (any, error) {
	var b []byte
	var ctype, ext string
	if format == "csv" {
		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		_ = cw.Write(headers)
		for _, r := range rows {
			_ = cw.Write(r)
		}
		cw.Flush()
		b, ctype, ext = buf.Bytes(), "text/csv", ".csv"
	} else {
		x, err := xlsx.Build(sheet, headers, rows)
		if err != nil {
			return nil, err
		}
		b, ctype, ext = x, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", ".xlsx"
	}
	return map[string]any{
		"filename":     basename + ext,
		"content_type": ctype,
		"data":         base64.StdEncoding.EncodeToString(b),
		"rows":         len(rows),
	}, nil
}

// wordlistLines returns the non-empty lines of a wordlist by GUID ("" -> none).
func (a *API) wordlistLines(guid string) []string {
	if guid == "" || a.Wordlists == nil {
		return nil
	}
	b, _, err := a.Wordlists.Content(guid)
	if err != nil {
		return nil
	}
	var out []string
	for _, ln := range strings.Split(string(b), "\n") {
		if s := strings.TrimSpace(ln); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func cleanDomains(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range in {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

// reconStart creates a tenant-recon campaign for a client (one job per selected
// domain) and launches it; the campaign GUID is the execution id.
func (a *API) reconStart(p *req) (any, error) {
	client, err := a.Store.GetClientByGUID(p.GUID)
	if err != nil {
		return nil, notFound("client not found")
	}
	domains := cleanDomains(p.Domains)
	if len(domains) == 0 {
		return nil, badReq("selecione ao menos um domínio")
	}
	if hosts, _ := a.Store.ListDockerHosts(true); len(hosts) == 0 {
		return nil, badReq("nenhum host Docker habilitado — configure um host em Configuração → Docker")
	}
	camp := &spraydb.Campaign{
		ClientID: client.ID, Name: "Recon " + client.Name, Mode: spraydb.ModeTenantRecon,
		Domain: domains[0], Sprayer: "trevorspray", Profile: spraydb.ProfileDirect,
		Status: spraydb.CampaignDraft, MaxTries: 3,
	}
	if err := a.Store.CreateCampaign(camp); err != nil {
		return nil, err
	}
	jobs := make([]*spraydb.Job, len(domains))
	for i, d := range domains {
		jobs[i] = &spraydb.Job{CampaignID: camp.ID, Index: i, TargetFile: "recon_" + d, Content: d}
	}
	if err := a.Store.CreateJobs(jobs); err != nil {
		return nil, err
	}
	_ = a.Store.SetCampaignTotalJobs(camp.ID, len(jobs))
	if a.StartCampaign != nil {
		a.StartCampaign(camp.ID)
	}
	return map[string]any{"run": camp, "jobs": len(jobs)}, nil
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}
func orInt(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}
