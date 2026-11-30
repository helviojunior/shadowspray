// Package webhook renders and sends ShadowSpray credential-found webhooks and
// records each call in the external_calls audit trail. It implements the
// orchestrator's credential notifier.
package webhook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/helviojunior/shadowspray/pkg/log"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"github.com/helviojunior/shadowspray/pkg/sprayer"
)

const maskedValue = "***"

// Engine sends webhooks and audits them.
type Engine struct {
	store  *spraydb.Store
	client *http.Client
}

// New creates an Engine.
func New(store *spraydb.Store) *Engine {
	return &Engine{store: store, client: &http.Client{Timeout: 15 * time.Second}}
}

// Result is the outcome of one send (per recipient).
type Result struct {
	Recipient string `json:"recipient"`
	Status    int    `json:"status"`
	Response  string `json:"response"`
	Error     string `json:"error"`
}

// render substitutes {key} placeholders from vars.
func render(tmpl string, vars map[string]string) string {
	out := tmpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return out
}

// Fire sends the webhook once per recipient (or once if none) and returns the
// per-send results. Every call is audited.
func (e *Engine) Fire(ctx context.Context, w *spraydb.Webhook, vars map[string]string) []Result {
	recipients := w.Recipients
	if len(recipients) == 0 {
		recipients = []string{""}
	}
	var results []Result
	for _, rcpt := range recipients {
		v := make(map[string]string, len(vars)+1)
		for k, val := range vars {
			v[k] = val
		}
		v["recipient"] = rcpt
		results = append(results, e.send(ctx, w, v, rcpt))
	}
	return results
}

func (e *Engine) send(ctx context.Context, w *spraydb.Webhook, vars map[string]string, rcpt string) Result {
	method := w.Method
	if method == "" {
		method = http.MethodPost
	}
	target := render(w.URL, vars)
	body, contentType := e.buildBody(w, vars)

	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(body))
	if err != nil {
		return Result{Recipient: rcpt, Error: err.Error()}
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	// Custom headers (values rendered; secrets sent in full).
	auditHeaders := map[string]string{}
	for _, h := range w.Headers {
		if h.Key == "" {
			continue
		}
		val := render(h.Value, vars)
		req.Header.Set(h.Key, val)
		if h.Secret {
			auditHeaders[h.Key] = maskedValue
		} else {
			auditHeaders[h.Key] = val
		}
	}
	if contentType != "" {
		auditHeaders["Content-Type"] = contentType
	}

	start := time.Now()
	resp, err := e.client.Do(req)
	dur := int(time.Since(start).Milliseconds())

	res := Result{Recipient: rcpt}
	var status int
	var respText string
	if err != nil {
		res.Error = err.Error()
	} else {
		status = resp.StatusCode
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		resp.Body.Close()
		respText = string(b)
		res.Status = status
		res.Response = respText
	}

	e.audit(w, method, target, auditHeaders, body, status, dur, respText, res.Error)
	return res
}

// buildBody renders the request body per content type.
func (e *Engine) buildBody(w *spraydb.Webhook, vars map[string]string) (body, contentType string) {
	switch {
	case w.ContentType == "application/x-www-form-urlencoded":
		if strings.TrimSpace(w.BodyTemplate) != "" {
			return render(w.BodyTemplate, vars), w.ContentType
		}
		form := url.Values{}
		for k, v := range vars {
			form.Set(k, v)
		}
		return form.Encode(), w.ContentType
	case w.ContentType == "application/json" || w.ContentType == "":
		if strings.TrimSpace(w.BodyTemplate) != "" {
			return render(w.BodyTemplate, vars), "application/json"
		}
		b, _ := json.Marshal(vars)
		return string(b), "application/json"
	default: // custom: raw template with the given content type
		return render(w.BodyTemplate, vars), w.ContentType
	}
}

func (e *Engine) audit(w *spraydb.Webhook, method, target string, headers map[string]string, body string, status, dur int, respText, errMsg string) {
	if e.store == nil {
		return
	}
	hdrJSON, _ := json.Marshal(headers)
	_, _ = e.store.InsertExternalCall(&spraydb.ExternalCall{
		InstanceID:  "backend",
		Provider:    "webhook",
		Context:     w.Name,
		Method:      method,
		URL:         target,
		StatusCode:  status,
		DurationMS:  dur,
		ReqHeaders:  string(hdrJSON),
		ReqPayload:  truncate(body, 8192),
		RespPayload: truncate(respText, 8192),
		Error:       errMsg,
		SrcRowID:    fmt.Sprintf("wh-%d-%d", w.ID, time.Now().UnixNano()),
	})
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// VarsFor builds the interpolation variables from a found credential.
func VarsFor(c sprayer.Credential, campaign, instance string) map[string]string {
	return map[string]string{
		"username": c.Username,
		"password": c.Password,
		"domain":   c.Domain,
		"ip":       c.IP,
		"campaign": campaign,
		"instance": instance,
	}
}

// SampleVars returns example variables for a webhook test send.
func SampleVars() map[string]string {
	return map[string]string{
		"username": "jdoe@example.com", "password": "S3cr3t!", "domain": "example.com",
		"ip": "203.0.113.10", "campaign": "test-campaign", "instance": "test-instance",
	}
}

// CredentialFound implements orchestrator.Notifier: it fires every enabled
// webhook subscribed to the credential-found event.
func (e *Engine) CredentialFound(c sprayer.Credential, campaign *spraydb.Campaign) {
	name := ""
	if campaign != nil {
		name = campaign.Name
	}
	e.fireEvent(spraydb.EventCredentialFound, VarsFor(c, name, ""))
}

// CampaignCompleted fires webhooks subscribed to the campaign-completed event
// with a summary (campaign name/domain + the provided counts).
func (e *Engine) CampaignCompleted(campaign *spraydb.Campaign, summary map[string]string) {
	vars := map[string]string{}
	for k, v := range summary {
		vars[k] = v
	}
	if campaign != nil {
		vars["campaign"] = campaign.Name
		vars["domain"] = campaign.Domain
	}
	e.fireEvent(spraydb.EventCampaignCompleted, vars)
}

func (e *Engine) fireEvent(event string, vars map[string]string) {
	hooks, err := e.store.ListWebhooksForEvent(event)
	if err != nil || len(hooks) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, w := range hooks {
		for _, r := range e.Fire(ctx, w, vars) {
			if r.Error != "" {
				log.Warn("webhook send failed", "webhook", w.Name, "event", event, "err", r.Error)
			}
		}
	}
}
