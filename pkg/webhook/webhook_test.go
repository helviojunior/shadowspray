package webhook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

func openStore(t *testing.T) *spraydb.Store {
	t.Helper()
	s, err := spraydb.Open(t.TempDir() + "/shadowspray.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestFireRendersAndMasksSecret(t *testing.T) {
	var gotAuth, gotCT, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotCT = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.WriteHeader(201)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	store := openStore(t)
	wh := &spraydb.Webhook{
		Name: "slack", Enabled: true, Event: spraydb.EventCredentialFound, URL: srv.URL,
		Method: "POST", ContentType: "application/json",
		BodyTemplate: `{"user":"{username}","pw":"{password}","to":"{recipient}"}`,
		Recipients:   []string{"5541999"},
		Headers:      []spraydb.WebhookHeader{{Key: "Authorization", Value: "Bearer SECRET-{password}", Secret: true}},
	}
	if err := store.CreateWebhook(wh); err != nil {
		t.Fatal(err)
	}

	e := New(store)
	res := e.Fire(context.Background(), wh, VarsFor(sprayer.Credential{Username: "bob", Password: "P@ss", Domain: "acme.com"}, "camp", "inst"))
	if len(res) != 1 || res[0].Status != 201 {
		t.Fatalf("unexpected results: %+v", res)
	}

	// Real header value and rendered body reached the server.
	if gotAuth != "Bearer SECRET-P@ss" {
		t.Fatalf("auth header wrong: %q", gotAuth)
	}
	if !strings.Contains(gotCT, "application/json") {
		t.Fatalf("content-type wrong: %q", gotCT)
	}
	var body map[string]string
	_ = json.Unmarshal([]byte(gotBody), &body)
	if body["user"] != "bob" || body["pw"] != "P@ss" || body["to"] != "5541999" {
		t.Fatalf("body not rendered: %s", gotBody)
	}

	// Audit row stored with the secret header MASKED.
	calls, _ := store.ListExternalCalls(spraydb.ExternalCallFilter{Provider: "webhook"})
	if len(calls) != 1 {
		t.Fatalf("expected 1 audited webhook call, got %d", len(calls))
	}
	if !strings.Contains(calls[0].ReqHeaders, "***") || strings.Contains(calls[0].ReqHeaders, "SECRET-P@ss") {
		t.Fatalf("secret header not masked in audit: %s", calls[0].ReqHeaders)
	}
}

func TestFormBodyAndCredentialFound(t *testing.T) {
	var gotBody, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCT = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
	}))
	defer srv.Close()

	store := openStore(t)
	wh := &spraydb.Webhook{
		Name: "form", Enabled: true, Event: spraydb.EventCredentialFound, URL: srv.URL,
		Method: "POST", ContentType: "application/x-www-form-urlencoded",
	}
	if err := store.CreateWebhook(wh); err != nil {
		t.Fatal(err)
	}

	// CredentialFound (the orchestrator path) fires the enabled webhook.
	New(store).CredentialFound(sprayer.Credential{Username: "alice", Password: "pw", Domain: "acme.com", IP: "1.1.1.1"}, &spraydb.Campaign{Name: "c"})

	if !strings.Contains(gotCT, "x-www-form-urlencoded") {
		t.Fatalf("content-type wrong: %q", gotCT)
	}
	if !strings.Contains(gotBody, "username=alice") || !strings.Contains(gotBody, "campaign=c") {
		t.Fatalf("form body wrong: %q", gotBody)
	}
}

func TestMaskWebhookInListIsHandledByAPI(t *testing.T) {
	// Sanity: the store returns the real secret value; masking is the API's job.
	store := openStore(t)
	wh := &spraydb.Webhook{Name: "h", URL: "http://x", Headers: []spraydb.WebhookHeader{{Key: "X-Api-Token", Value: "topsecret", Secret: true}}}
	if err := store.CreateWebhook(wh); err != nil {
		t.Fatal(err)
	}
	got, _ := store.GetWebhookByGUID(wh.GUID)
	if got.Headers[0].Value != "topsecret" {
		t.Fatalf("store should keep the real value, got %q", got.Headers[0].Value)
	}
}
