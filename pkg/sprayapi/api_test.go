package sprayapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/helviojunior/shadowspray/pkg/api"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
)

func newAPI(t *testing.T) (*API, *spraydb.Store) {
	t.Helper()
	s, err := spraydb.Open(t.TempDir() + "/shadowspray.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &API{Store: s, Title: "ShadowSpray", Auth: true}, s
}

func call(t *testing.T, a *API, action string, payload any) any {
	t.Helper()
	raw, _ := json.Marshal(payload)
	res, err := a.Dispatch(action, raw, api.Caller{Username: "tester"})
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return res
}

func TestCampaignCreateAndList(t *testing.T) {
	a, s := newAPI(t)
	started := make(chan int64, 1)
	a.StartCampaign = func(id int64) { started <- id }

	client := call(t, a, "client_create", map[string]any{"name": "ACME", "domains": []string{"acme.com"}}).(*spraydb.Client)
	res := call(t, a, "campaign_create", map[string]any{
		"name": "acme", "mode": "spray", "domain": "acme.com", "client_guid": client.GUID,
		"users": []string{"bob", "alice"}, "passwords": []string{"P1", "P2"},
		"min_lines": 1, "max_lines": 2,
	}).(map[string]any)
	nJobs := res["jobs"].(int) // blocks (depends on random split)
	if nJobs < 1 {
		t.Fatalf("expected at least 1 job, got %d", nJobs)
	}
	camp := res["campaign"].(*spraydb.Campaign)

	list, _ := s.ListCampaigns()
	if len(list) != 1 {
		t.Fatalf("expected 1 campaign, got %d", len(list))
	}

	// Start requires an enabled host, then dispatches to the launcher.
	call(t, a, "host_create", map[string]any{"host_name": "h1", "kind": "local", "enabled": true})
	call(t, a, "campaign_start", map[string]any{"guid": camp.GUID})
	if got := <-started; got != camp.ID {
		t.Fatalf("launcher got %d want %d", got, camp.ID)
	}

	// job_list count matches the created blocks; total spray lines == 4 combos.
	jobs := call(t, a, "job_list", map[string]any{"campaign": camp.ID}).([]*spraydb.Job)
	if len(jobs) != nJobs {
		t.Fatalf("job_list %d != created %d", len(jobs), nJobs)
	}
	lines := 0
	for _, j := range jobs {
		for _, ln := range strings.Split(strings.TrimSpace(j.Content), "\n") {
			if strings.TrimSpace(ln) != "" {
				lines++
			}
		}
	}
	if lines != 4 {
		t.Fatalf("expected 4 total spray lines, got %d", lines)
	}
}

func TestReconCampaignOneJob(t *testing.T) {
	a, _ := newAPI(t)
	client := call(t, a, "client_create", map[string]any{"name": "ACME", "domains": []string{"acme.com"}}).(*spraydb.Client)
	res := call(t, a, "campaign_create", map[string]any{"name": "recon", "mode": "tenant-recon", "domain": "acme.com", "client_guid": client.GUID}).(map[string]any)
	if res["jobs"].(int) != 1 {
		t.Fatalf("recon should make 1 job, got %v", res["jobs"])
	}
}

func TestCampaignVerifySpray(t *testing.T) {
	a, s := newAPI(t)
	client := call(t, a, "client_create", map[string]any{"name": "ACME", "domains": []string{"acme.com"}}).(*spraydb.Client)

	// Pre-seed: alice:P1 already tried, and a credential already found for carol.
	_ = s.InsertTriedLogin(&spraydb.TriedLogin{Domain: "acme.com", Username: "alice", Password: "P1", Status: "Invalid password"})
	_ = s.InsertCredential(&spraydb.Credential{Domain: "acme.com", Username: "carol", Password: "pw", IP: "1.1.1.1"})

	// Spray alice/bob/carol × P1 = 3 combos. alice:P1 already tried, carol owned,
	// so only bob:P1 is left to test.
	res := call(t, a, "campaign_verify", map[string]any{
		"mode": "spray", "domain": "acme.com", "client_guid": client.GUID,
		"users": []string{"alice", "bob", "carol"}, "passwords": []string{"P1"},
	}).(map[string]any)

	if res["total"].(int) != 3 {
		t.Fatalf("total = %v, want 3", res["total"])
	}
	if res["will_test"].(int) != 1 {
		t.Fatalf("will_test = %v, want 1 (bob:P1)", res["will_test"])
	}
	if res["already_tested"].(int) != 1 {
		t.Fatalf("already_tested = %v, want 1 (alice:P1)", res["already_tested"])
	}
	if res["already_found"].(int) != 1 {
		t.Fatalf("already_found = %v, want 1 (carol)", res["already_found"])
	}
}

func TestCampaignVerifyEnum(t *testing.T) {
	a, s := newAPI(t)
	client := call(t, a, "client_create", map[string]any{"name": "ACME", "domains": []string{"acme.com"}}).(*spraydb.Client)

	// alice already enumerated via onedrive.
	_ = s.InsertTriedLogin(&spraydb.TriedLogin{Domain: "acme.com", Username: "alice", Status: spraydb.StatusUserNotExist, Method: "onedrive"})

	// Same method onedrive: alice is deduped, only bob is left.
	res := call(t, a, "campaign_verify", map[string]any{
		"mode": "user-enum", "domain": "acme.com", "client_guid": client.GUID, "method": "onedrive",
		"users": []string{"alice", "bob"},
	}).(map[string]any)
	if res["total"].(int) != 2 || res["removed_dedup"].(int) != 1 || res["will_test"].(int) != 1 {
		t.Fatalf("onedrive verify wrong: %+v", res)
	}

	// A different method re-tests alice: nothing deduped.
	res2 := call(t, a, "campaign_verify", map[string]any{
		"mode": "user-enum", "domain": "acme.com", "client_guid": client.GUID, "method": "seamless_sso",
		"users": []string{"alice", "bob"},
	}).(map[string]any)
	if res2["removed_dedup"].(int) != 0 || res2["will_test"].(int) != 2 {
		t.Fatalf("seamless_sso verify should dedup nothing: %+v", res2)
	}
}

func TestTriedSearchAndHostsPools(t *testing.T) {
	a, s := newAPI(t)
	_ = s.InsertTriedLogin(&spraydb.TriedLogin{Domain: "acme.com", Username: "bob", Password: "P1", IP: "9.9.9.9", Status: "Invalid password"})
	_ = s.InsertTriedLogin(&spraydb.TriedLogin{Domain: "acme.com", Username: "alice", Password: "P2", IP: "8.8.8.8", Status: "Invalid password"})

	tried := call(t, a, "tried_list", map[string]any{"search": "bob"}).([]*spraydb.TriedLogin)
	if len(tried) != 1 || tried[0].Username != "bob" {
		t.Fatalf("tried search wrong: %+v", tried)
	}

	host := call(t, a, "host_create", map[string]any{"host_name": "h1", "kind": "remote", "endpoint": "tcp://1.2.3.4:2376", "enabled": true}).(*spraydb.DockerHost)
	if host.GUID == "" {
		t.Fatal("host guid not set")
	}
	hosts := call(t, a, "host_list", nil).([]*spraydb.DockerHost)
	if len(hosts) != 1 {
		t.Fatalf("expected 1 host, got %d", len(hosts))
	}

	pool := call(t, a, "pool_create", map[string]any{"pool_name": "p", "simultaneous": 4, "use_tor": true}).(*spraydb.SprayPool)
	if pool.Simultaneous != 4 {
		t.Fatalf("pool simultaneous wrong: %d", pool.Simultaneous)
	}

	call(t, a, "settings_set", map[string]any{"key": "branding.sidebar_color", "value": "#34d399"})
	got := call(t, a, "settings_get", map[string]any{"key": "branding.sidebar_color"}).(map[string]any)
	if got["value"] != "#34d399" {
		t.Fatalf("settings roundtrip wrong: %v", got)
	}
}

func TestUnknownAction(t *testing.T) {
	a, _ := newAPI(t)
	if _, err := a.Dispatch("nope", nil, api.Caller{}); err == nil {
		t.Fatal("expected error for unknown action")
	}
}
