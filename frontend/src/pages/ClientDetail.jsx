import { useCallback, useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { Pencil, PlayCircle, Terminal, RefreshCw, Copy } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { useToast } from "contexts/ToastContext";
import { PageHeader, Badge, Spinner, Table, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { AnsiOutput } from "lib/ansi";
import { cn } from "lib/utils";
import { Switch } from "components/ui/switch";

// Microsoft/Azure/Office infrastructure domains (and non-domain tokens) are
// filtered out of a client's related-domains display. Mirrors the backend
// filter so recon rows stored before that filter existed also render cleanly.
const MS_DOMAIN_SUFFIXES = [
  "microsoft.com", "microsoftonline.com", "microsoftazuread-sso.com", "windows.net",
  "windows.com", "office.com", "office365.com", "office.net", "outlook.com", "live.com",
  "sharepoint.com", "onmicrosoft.com", "msauth.net", "msftauth.net", "msauthimages.net",
  "msftauthimages.net", "msidentity.com", "msecnd.net", "gfx.ms", "azure.com", "azure.net",
  "azureedge.net", "azure-api.net", "azurefd.net", "azmap.dev", "bing.com", "skype.com",
  "trafficmanager.net", "cloudapp.net", "aadcdn.com", "measure.office.net",
];
const MS_DOMAIN_MARKERS = ["microsoftonline", "microsoftazuread", "msftauth", "msauth", "msidentity", "msftidentity", "msecnd", "aadcdn", "office365", "onmicrosoft", "windowsazure"];
function isNoiseDomain(d) {
  d = (d || "").toLowerCase().replace(/\.$/, "");
  if ([".json", ".xml", ".txt", ".html", ".htm", ".js", ".css"].some((t) => d.endsWith(t))) return true;
  if (d.endsWith(".microsoft") || d === "microsoft" || d.startsWith("microsoft.")) return true;
  if (MS_DOMAIN_MARKERS.some((m) => d.includes(m))) return true;
  return MS_DOMAIN_SUFFIXES.some((s) => d === s || d.endsWith("." + s));
}

// parseDomains turns the RelatedDomains JSON-array string into a filtered string[].
function parseDomains(s) {
  if (!s) return [];
  try {
    const a = JSON.parse(s);
    return Array.isArray(a) ? a.filter((d) => !isNoiseDomain(d)) : [];
  } catch { return []; }
}

function Field({ label, children }) {
  return (
    <div className="space-y-1">
      <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{label}</div>
      <div className="text-sm break-all">{children || "—"}</div>
    </div>
  );
}

function TenantCard({ ten }) {
  const { t } = useI18n();
  const toast = useToast();
  const [showRaw, setShowRaw] = useState(false);
  const copy = async (text) => {
    try { await navigator.clipboard.writeText(text); toast.success(t("common.copied")); } catch { /* */ }
  };
  const related = parseDomains(ten.RelatedDomains);
  return (
    <div className="rounded-lg border border-border bg-card p-5">
      <div className="mb-3 flex items-center justify-between">
        <h3 className="font-semibold">{ten.Domain}</h3>
        <Badge status={ten.NamespaceType === "Federated" ? "running" : "completed"}>{ten.NamespaceType || "—"}</Badge>
      </div>
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <Field label={t("clientDetail.tenant")}>{ten.TenantName}</Field>
        <Field label={t("clientDetail.tenantId")}>{ten.TenantID}</Field>
        <Field label={t("clientDetail.authUrl")}>{ten.AuthURL}</Field>
        <Field label={t("clientDetail.sts")}>{ten.STS}</Field>
        <Field label={t("clientDetail.brand")}>{ten.Brand}</Field>
        <Field label={t("clientDetail.collected")}>{fmtDate(ten.CreatedAt)}</Field>
      </div>
      <div className="mt-4 space-y-1">
        <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{t("clientDetail.relatedDomains")}</div>
        {related.length ? (
          <div className="flex flex-wrap gap-2">
            {related.map((d) => (
              <button key={d} type="button" onClick={() => copy(d)} title={t("common.copy")}
                className="rounded-full bg-muted px-2 py-0.5 text-xs transition-colors hover:bg-primary/20 hover:text-primary">
                {d}
              </button>
            ))}
          </div>
        ) : <div className="text-sm">—</div>}
      </div>
      {ten.Raw && (
        <div className="mt-3">
          <button className="text-xs text-primary hover:underline" onClick={() => setShowRaw((v) => !v)}>
            {showRaw ? t("clientDetail.hideOutput") : t("clientDetail.showOutput")}
          </button>
          {showRaw && <AnsiOutput text={ten.Raw} className="mt-2 max-h-80 rounded-md bg-black/80 p-3 text-[11px]" />}
        </div>
      )}
    </div>
  );
}

export default function ClientDetail() {
  const { guid } = useParams();
  const call = useCall();
  const { t, tf } = useI18n();
  const toast = useToast();
  const TABS = [
    { id: "overview", label: t("clientDetail.tabOverview") },
    { id: "recon", label: t("clientDetail.tabRecon") },
  ];
  const [tab, setTab] = useState("overview");
  const { data: client, loading } = useAsync(() => call("client_get", { guid }), [guid]);

  const [selected, setSelected] = useState([]);
  const [runs, setRuns] = useState([]);
  const [tenants, setTenants] = useState([]);
  const [busy, setBusy] = useState(false);

  const loadRecon = useCallback(async () => {
    try {
      const r = await call("recon_list", { guid });
      setRuns(r || []);
      const all = await call("tenant_list");
      setTenants(all || []);
    } catch { /* ignore */ }
  }, [call, guid]);

  // Load tenant recon results on mount too, so the overview "Recon Information"
  // card is populated without opening the Recon tab.
  useEffect(() => { call("tenant_list").then((x) => setTenants(x || [])).catch(() => {}); }, [call]);
  useEffect(() => { if (tab === "recon") loadRecon(); }, [tab, loadRecon]);
  // Poll while a recon run is in progress.
  useEffect(() => {
    if (tab !== "recon") return;
    const anyRunning = runs.some((x) => ["running", "pending"].includes(x.run.Status));
    if (!anyRunning) return;
    const id = setInterval(loadRecon, 3000);
    return () => clearInterval(id);
  }, [tab, runs, loadRecon]);

  useEffect(() => { if (client) setSelected(client.Domains || []); }, [client]);

  if (loading || !client) return <Spinner />;

  const toggle = (d) => setSelected((s) => (s.includes(d) ? s.filter((x) => x !== d) : [...s, d]));

  const startRecon = async () => {
    if (selected.length === 0) { toast.error(t("clientDetail.errNoDomainSelected")); return; }
    setBusy(true);
    try {
      await call("recon_start", { guid, domains: selected });
      toast.success(t("clientDetail.reconStarted"));
      setTimeout(loadRecon, 600);
    } catch (e) { toast.error(e.message || t("clientDetail.reconStartFailed")); }
    finally { setBusy(false); }
  };

  const clientTenants = tenants.filter((t) => (client.Domains || []).includes(t.Domain));
  const copy = async (text) => {
    try { await navigator.clipboard.writeText(text); toast.success(t("common.copied")); }
    catch { /* clipboard unavailable */ }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={client.Name}
        subtitle={tf("clientDetail.domainCount", { n: (client.Domains || []).length })}
        actions={<Link to={`/clients/${guid}/edit`}><Button size="sm" variant="outline"><Pencil className="h-4 w-4" /> {t("common.edit")}</Button></Link>}
      />

      <div className="flex gap-1 border-b border-border">
        {TABS.map((tb) => (
          <button key={tb.id} onClick={() => setTab(tb.id)}
            className={cn("px-4 py-2 text-sm font-medium border-b-2 -mb-px transition-colors",
              tab === tb.id ? "border-primary text-foreground" : "border-transparent text-muted-foreground hover:text-foreground")}>
            {tb.label}
          </button>
        ))}
      </div>

      {tab === "overview" && (
        <div className="space-y-6">
          <div className="grid gap-5 rounded-lg border border-border bg-card p-6 sm:grid-cols-2">
            <Field label={t("common.name")}>{client.Name}</Field>
            <Field label={t("common.created")}>{fmtDate(client.CreatedAt)}</Field>
            <div className="sm:col-span-2 space-y-1">
              <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{t("common.domains")}</div>
              <div className="flex flex-wrap gap-2">
                {(client.Domains || []).map((d) => (
                  <button key={d} type="button" onClick={() => copy(d)} title={t("common.copy")}
                    className="rounded-full bg-muted px-2 py-0.5 text-xs transition-colors hover:bg-primary/20 hover:text-primary">
                    {d}
                  </button>
                ))}
              </div>
            </div>
          </div>

          <div className="space-y-5 rounded-lg border border-border bg-card p-6">
            <h2 className="font-semibold">{t("clientDetail.reconInfo")}</h2>
            {clientTenants.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("clientDetail.noReconYet")}</p>
            ) : (
              <div className="space-y-6">
                {clientTenants.map((ten) => {
                  const others = parseDomains(ten.RelatedDomains);
                  return (
                    <div key={ten.ID} className="space-y-4">
                      {clientTenants.length > 1 && <div className="text-sm font-semibold">{ten.Domain}</div>}
                      <Field label={t("clientDetail.sharepointUrl")}>
                        {ten.SharepointURL ? (
                          <span className="inline-flex items-center gap-2">
                            <a href={ten.SharepointURL} target="_blank" rel="noreferrer" className="break-all text-primary hover:underline">{ten.SharepointURL}</a>
                            <button type="button" onClick={() => copy(ten.SharepointURL)} title={t("common.copy")} className="text-muted-foreground transition-colors hover:text-foreground"><Copy className="h-3.5 w-3.5" /></button>
                          </span>
                        ) : "—"}
                      </Field>
                      <Field label={t("clientDetail.spf")}>
                        {ten.SPF ? <code className="break-all text-xs">{ten.SPF}</code> : "—"}
                      </Field>
                      <Field label={t("clientDetail.otherDomains")}>
                        {others.length ? (
                          <div className="flex flex-wrap gap-2">
                            {others.map((d) => (
                              <button key={d} type="button" onClick={() => copy(d)} title={t("common.copy")}
                                className="rounded-full bg-muted px-2 py-0.5 text-xs transition-colors hover:bg-primary/20 hover:text-primary">
                                {d}
                              </button>
                            ))}
                          </div>
                        ) : "—"}
                      </Field>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}

      {tab === "recon" && (
        <div className="space-y-6">
          <div className="rounded-lg border border-border bg-card p-5">
            <h2 className="mb-3 font-semibold">{t("clientDetail.startRecon")}</h2>
            <p className="mb-3 text-sm text-muted-foreground">{t("clientDetail.startReconDesc")}</p>
            <div className="flex flex-wrap gap-3">
              {(client.Domains || []).map((d) => (
                <label key={d} className="flex items-center gap-2 rounded-md border border-border px-3 py-1.5 text-sm">
                  <Switch checked={selected.includes(d)} onChange={() => toggle(d)} /> {d}
                </label>
              ))}
            </div>
            <div className="mt-4">
              <Button onClick={startRecon} loading={busy}><PlayCircle className="h-4 w-4" /> {t("clientDetail.startRecon")}</Button>
            </div>
          </div>

          <div>
            <div className="mb-3 flex items-center justify-between">
              <h2 className="text-lg font-semibold">{t("clientDetail.runs")}</h2>
              <Button size="sm" variant="outline" onClick={loadRecon}><RefreshCw className="h-4 w-4" /> {t("common.refresh")}</Button>
            </div>
            <Table
              rowKey={(r) => r.run.GUID}
              empty={t("clientDetail.emptyRuns")}
              columns={[
                { key: "id", header: t("clientDetail.run"), render: (r) => <code className="text-xs">{r.run.GUID.slice(0, 8)}</code> },
                { key: "status", header: t("common.status"), render: (r) => <Badge status={r.run.Status} /> },
                { key: "domains", header: t("common.domains"), render: (r) => r.run.TotalJobs },
                { key: "progress", header: t("clientDetail.completed"), render: (r) => `${r.stats?.completed || 0}/${r.run.TotalJobs}` },
                { key: "created", header: t("clientDetail.started"), render: (r) => fmtDate(r.run.CreatedAt) },
                { key: "console", header: "", render: (r) => <Link className="text-primary hover:underline" to={`/console?campaign=${r.run.ID}`} title={t("clientDetail.console")} onClick={(e) => e.stopPropagation()}><Terminal className="h-4 w-4" /></Link> },
              ]}
              rows={runs}
            />
          </div>

          <div>
            <h2 className="mb-3 text-lg font-semibold">{t("clientDetail.extractedInfo")}</h2>
            {clientTenants.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("clientDetail.noTenantInfo")}</p>
            ) : (
              <div className="grid gap-4">
                {clientTenants.map((ten) => <TenantCard key={ten.ID} ten={ten} />)}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
