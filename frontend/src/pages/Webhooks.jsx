import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Plus, Trash2, Send, Pencil, X, Search, ChevronUp } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Spinner, Badge, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Card, CardContent } from "components/ui/card";
import { Modal } from "components/ui/modal";

const CTYPES = ["application/json", "application/x-www-form-urlencoded", "custom"];
const EMPTY = {
  webhook_name: "", url: "", method: "POST", content_type: "application/json",
  body_template: '{"user":"{username}","pass":"{password}"}', enabled: true,
  event: "credential_found", recipients: [], headers: [],
};

export default function Webhooks() {
  const call = useCall();
  const { t, tf } = useI18n();
  const navigate = useNavigate();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("webhook_list"), []);
  const [testResult, setTestResult] = useState(null);
  const [f, setF] = useState(EMPTY);
  const [rcpt, setRcpt] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const [showForm, setShowForm] = useState(false);
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));
  const addRcpt = () => { if (rcpt.trim()) { set("recipients", [...f.recipients, rcpt.trim()]); setRcpt(""); } };
  const addHeader = () => set("headers", [...f.headers, { key: "", value: "", secret: false }]);
  const setHeader = (i, k, v) => set("headers", f.headers.map((h, j) => (j === i ? { ...h, [k]: v } : h)));

  const create = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try { await call("webhook_create", f); setF(EMPTY); setRcpt(""); setShowForm(false); reload(); }
    catch (e2) { setErr(e2.message || t("common.failed")); }
    finally { setBusy(false); }
  };
  const del = async (w) => {
    if (await confirm({ title: tf("webhooks.confirmRemove", { name: w.Name }), variant: "danger" })) {
      await call("webhook_delete", { guid: w.GUID }); reload();
    }
  };
  const test = async (guid) => { setTestResult(await call("webhook_test", { guid })); };
  const list = (data || []).filter((w) => !q || w.Name.toLowerCase().includes(q.toLowerCase()) || (w.URL || "").toLowerCase().includes(q.toLowerCase()));

  return (
    <div className="space-y-6">
      <PageHeader title={t("webhooks.title")} subtitle={t("webhooks.subtitle")} actions={
        <Button size="sm" variant={showForm ? "outline" : "default"} onClick={() => setShowForm((v) => !v)}>
          {showForm ? <ChevronUp className="h-4 w-4" /> : <Plus className="h-4 w-4" />} {showForm ? t("common.close") : t("webhooks.addWebhook")}
        </Button>
      } />

      {showForm && (
      <Card>
        <div className="p-6">
          <h2 className="font-semibold">{t("webhooks.newWebhook")}</h2>
          <p className="mb-4 text-sm text-muted-foreground">{t("webhooks.newWebhookDesc")}</p>
          <form onSubmit={create} className="space-y-5">
            {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <div className="space-y-1.5"><Label>{t("common.name")}</Label><Input value={f.webhook_name} onChange={(e) => set("webhook_name", e.target.value)} required /></div>
              <div className="space-y-1.5 lg:col-span-3"><Label>{t("webhooks.url")}</Label><Input value={f.url} onChange={(e) => set("url", e.target.value)} placeholder={t("webhooks.urlPlaceholder")} required /></div>
              <div className="space-y-1.5">
                <Label>{t("webhooks.method")}</Label>
                <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.method} onChange={(e) => set("method", e.target.value)}>
                  {["POST", "PUT", "GET"].map((m) => <option key={m}>{m}</option>)}
                </select>
              </div>
              <div className="space-y-1.5">
                <Label>{t("webhooks.postType")}</Label>
                <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.content_type} onChange={(e) => set("content_type", e.target.value)}>
                  {CTYPES.map((c) => <option key={c}>{c}</option>)}
                </select>
              </div>
              <div className="space-y-1.5">
                <Label>{t("webhooks.event")}</Label>
                <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.event} onChange={(e) => set("event", e.target.value)}>
                  <option value="credential_found">{t("webhooks.eventCredentialFound")}</option>
                  <option value="campaign_completed">{t("webhooks.eventCampaignCompleted")}</option>
                </select>
              </div>
              <label className="flex items-end gap-2 text-sm pb-2"><input type="checkbox" checked={f.enabled} onChange={(e) => set("enabled", e.target.checked)} /> {t("common.enabled")}</label>
            </div>

            <div className="space-y-1.5">
              <Label>{t("webhooks.bodyLabel")}</Label>
              <textarea className="h-28 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.body_template} onChange={(e) => set("body_template", e.target.value)} />
            </div>

            <div className="space-y-2">
              <Label>{t("webhooks.recipients")}</Label>
              <div className="flex flex-wrap gap-2">
                {f.recipients.map((r, i) => (
                  <span key={i} className="inline-flex items-center gap-1 rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">
                    {r}<button type="button" onClick={() => set("recipients", f.recipients.filter((_, j) => j !== i))}><X className="h-3 w-3" /></button>
                  </span>
                ))}
              </div>
              <div className="flex gap-2 max-w-xl">
                <Input value={rcpt} onChange={(e) => setRcpt(e.target.value)} onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), addRcpt())} placeholder={t("webhooks.recipientPlaceholder")} />
                <Button type="button" variant="outline" onClick={addRcpt}>{t("common.add")}</Button>
              </div>
            </div>

            <div className="space-y-2">
              <div className="flex items-center justify-between max-w-2xl">
                <Label>{t("webhooks.customHeaders")}</Label>
                <Button type="button" size="sm" variant="outline" onClick={addHeader}><Plus className="h-3 w-3" /> {t("webhooks.headerBtn")}</Button>
              </div>
              {f.headers.map((h, i) => (
                <div key={i} className="flex items-center gap-2 max-w-2xl">
                  <Input className="flex-1" placeholder={t("webhooks.headerKeyPlaceholder")} value={h.key} onChange={(e) => setHeader(i, "key", e.target.value)} />
                  <Input className="flex-1" placeholder={t("webhooks.headerValuePlaceholder")} value={h.value} onChange={(e) => setHeader(i, "value", e.target.value)} />
                  <label className="flex items-center gap-1 text-xs text-muted-foreground"><input type="checkbox" checked={h.secret} onChange={(e) => setHeader(i, "secret", e.target.checked)} /> {t("webhooks.secret")}</label>
                  <button type="button" onClick={() => set("headers", f.headers.filter((_, j) => j !== i))}><X className="h-4 w-4 text-red-500" /></button>
                </div>
              ))}
            </div>

            <Button type="submit" loading={busy}><Plus className="h-4 w-4" /> {t("webhooks.addWebhook")}</Button>
          </form>
        </div>
      </Card>
      )}

      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 p-6 pb-3">
          <div><h2 className="font-semibold">{t("webhooks.registered")}</h2><p className="text-sm text-muted-foreground">{tf("common.inSystem", { n: (data || []).length })}</p></div>
          <div className="relative w-full max-w-xs">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input className="pl-9" placeholder={t("webhooks.searchPlaceholder")} value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
        </div>
        <CardContent>
          {loading ? <Spinner /> : (
            <Table
              rowKey={(w) => w.GUID}
              onRowClick={(w) => navigate(`/webhooks/${w.GUID}/edit`)}
              empty={t("webhooks.empty")}
              columns={[
                { key: "name", header: t("common.name"), render: (w) => <span className="font-medium">{w.Name}</span> },
                { key: "event", header: t("webhooks.event"), render: (w) => w.Event },
                { key: "enabled", header: "", render: (w) => <Badge status={w.Enabled ? "healthy" : "unknown"}>{w.Enabled ? t("common.active") : t("common.inactive")}</Badge> },
                { key: "url", header: t("webhooks.url"), render: (w) => <span className="block max-w-xs truncate font-mono text-xs">{w.URL}</span> },
                { key: "ct", header: t("common.type"), render: (w) => w.ContentType },
                { key: "rcpt", header: t("webhooks.recipientsCol"), render: (w) => (w.Recipients || []).length || "—" },
                {
                  key: "act", header: "", render: (w) => (
                    <div className="flex gap-2" onClick={(e) => e.stopPropagation()}>
                      <button className="text-primary hover:underline" onClick={() => test(w.GUID)} title={t("common.test")}><Send className="h-4 w-4" /></button>
                      <button className="text-foreground/70 hover:text-foreground" onClick={() => navigate(`/webhooks/${w.GUID}/edit`)} title={t("common.edit")}><Pencil className="h-4 w-4" /></button>
                      <button className="text-red-500 hover:underline" onClick={() => del(w)} title={t("common.remove")}><Trash2 className="h-4 w-4" /></button>
                    </div>
                  ),
                },
              ]}
              rows={list}
            />
          )}
        </CardContent>
      </Card>

      <Modal open={!!testResult} onClose={() => setTestResult(null)} title={t("webhooks.testResult")} size="lg">
        <pre className="max-h-80 overflow-auto rounded-md bg-muted p-3 text-left font-mono text-xs">{JSON.stringify(testResult, null, 2)}</pre>
      </Modal>
    </div>
  );
}
