import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Plus, Activity, Search, ChevronUp } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Card, CardContent } from "components/ui/card";

const EMPTY = { host_name: "", kind: "local", endpoint: "", tls_ca: "", tls_cert: "", tls_key: "", enabled: true };

export default function Hosts() {
  const call = useCall();
  const { t, tf } = useI18n();
  const navigate = useNavigate();
  const { data, loading, reload } = useAsync(() => call("host_list"), []);
  const [f, setF] = useState(EMPTY);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const [showForm, setShowForm] = useState(false);
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  const create = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try { await call("host_create", f); setF(EMPTY); setShowForm(false); reload(); }
    catch (e2) { setErr(e2.message || t("common.failed")); }
    finally { setBusy(false); }
  };
  const check = async (guid) => { await call("host_check", { guid }); setTimeout(reload, 1500); };
  const list = (data || []).filter((h) => !q || h.Name.toLowerCase().includes(q.toLowerCase()) || (h.Endpoint || "").includes(q));

  return (
    <div className="space-y-6">
      <PageHeader title="Docker" subtitle={t("hosts.subtitle")} actions={
        <Button size="sm" variant={showForm ? "outline" : "default"} onClick={() => setShowForm((v) => !v)}>
          {showForm ? <ChevronUp className="h-4 w-4" /> : <Plus className="h-4 w-4" />} {showForm ? t("common.close") : `${t("common.add")} ${t("hosts.host")}`}
        </Button>
      } />

      {showForm && (
      <Card>
        <div className="p-6">
          <h2 className="font-semibold">{t("hosts.newHost")}</h2>
          <p className="mb-4 text-sm text-muted-foreground">{t("hosts.newDesc")}</p>
          <form onSubmit={create} className="space-y-4">
            {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <div className="space-y-1.5"><Label>{t("hosts.hostName")}</Label><Input value={f.host_name} onChange={(e) => set("host_name", e.target.value)} placeholder="docker-01" required /></div>
              <div className="space-y-1.5">
                <Label>{t("common.type")}</Label>
                <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.kind}
                  onChange={(e) => { const kind = e.target.value; setF((p) => ({ ...p, kind, endpoint: kind === "local" ? "" : p.endpoint })); }}>
                  <option value="local">{t("hosts.kindLocal")}</option>
                  <option value="remote">{t("hosts.kindRemote")}</option>
                </select>
              </div>
              <div className="space-y-1.5"><Label>Endpoint</Label><Input value={f.endpoint} onChange={(e) => set("endpoint", e.target.value)} placeholder={f.kind === "local" ? t("hosts.endpointLocalPlaceholder") : "tcp://10.0.0.5:2376"} /></div>
            </div>
            {f.kind === "remote" && (
              <div className="grid gap-4 lg:grid-cols-3">
                <div className="space-y-1.5"><Label>TLS CA (PEM)</Label><textarea className="h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.tls_ca} onChange={(e) => set("tls_ca", e.target.value)} /></div>
                <div className="space-y-1.5"><Label>TLS cert (PEM)</Label><textarea className="h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.tls_cert} onChange={(e) => set("tls_cert", e.target.value)} /></div>
                <div className="space-y-1.5"><Label>TLS key (PEM)</Label><textarea className="h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.tls_key} onChange={(e) => set("tls_key", e.target.value)} /></div>
              </div>
            )}
            <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.enabled} onChange={(e) => set("enabled", e.target.checked)} /> {t("common.enabled")}</label>
            <Button type="submit" loading={busy}><Plus className="h-4 w-4" /> {t("common.add")} {t("hosts.host")}</Button>
          </form>
        </div>
      </Card>
      )}

      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 p-6 pb-3">
          <div><h2 className="font-semibold">{t("hosts.registered")}</h2><p className="text-sm text-muted-foreground">{tf("hosts.countInSystem", { n: (data || []).length })}</p></div>
          <div className="relative w-full max-w-xs">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input className="pl-9" placeholder={t("hosts.searchPlaceholder")} value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
        </div>
        <CardContent>
          {loading ? <Spinner /> : (
            <Table
              rowKey={(h) => h.GUID}
              onRowClick={(h) => navigate(`/hosts/${h.GUID}`)}
              empty={t("hosts.empty")}
              columns={[
                { key: "name", header: t("common.name"), render: (h) => <span className="font-medium">{h.Name}</span> },
                { key: "kind", header: t("common.type"), render: (h) => h.Kind },
                { key: "endpoint", header: "Endpoint", render: (h) => <code className="text-xs">{h.Endpoint || "(DOCKER_HOST/socket)"}</code> },
                { key: "status", header: t("common.status"), render: (h) => <Badge status={h.Status} /> },
                { key: "image", header: t("hosts.image"), render: (h) => (h.ImageReady ? t("hosts.ready") : "—") },
                { key: "ver", header: "Docker", render: (h) => h.Version || "—" },
                { key: "check", header: t("hosts.lastCheck"), render: (h) => fmtDate(h.LastCheck) },
                { key: "act", header: "", render: (h) => (
                  <div onClick={(e) => e.stopPropagation()}>
                    <button className="text-blue-500 hover:underline" onClick={() => check(h.GUID)} title={t("hosts.check")}><Activity className="h-4 w-4" /></button>
                  </div>
                ) },
              ]}
              rows={list}
            />
          )}
        </CardContent>
      </Card>
    </div>
  );
}
