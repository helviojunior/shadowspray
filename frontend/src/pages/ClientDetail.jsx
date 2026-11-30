import { useCallback, useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { Pencil, PlayCircle, Terminal, RefreshCw } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useToast } from "contexts/ToastContext";
import { PageHeader, Badge, Spinner, Table, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { cn } from "lib/utils";

const TABS = [
  { id: "overview", label: "Dados gerais" },
  { id: "recon", label: "Recon" },
];

function Field({ label, children }) {
  return (
    <div className="space-y-1">
      <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{label}</div>
      <div className="text-sm break-all">{children || "—"}</div>
    </div>
  );
}

function TenantCard({ t }) {
  const [showRaw, setShowRaw] = useState(false);
  return (
    <div className="rounded-lg border border-border bg-card p-5">
      <div className="mb-3 flex items-center justify-between">
        <h3 className="font-semibold">{t.Domain}</h3>
        <Badge status={t.NamespaceType === "Federated" ? "running" : "completed"}>{t.NamespaceType || "—"}</Badge>
      </div>
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <Field label="Tenant">{t.TenantName}</Field>
        <Field label="Tenant ID">{t.TenantID}</Field>
        <Field label="Auth URL">{t.AuthURL}</Field>
        <Field label="STS">{t.STS}</Field>
        <Field label="Brand">{t.Brand}</Field>
        <Field label="Coletado">{fmtDate(t.CreatedAt)}</Field>
        <Field label="Domínios relacionados">{t.RelatedDomains}</Field>
      </div>
      {t.Raw && (
        <div className="mt-3">
          <button className="text-xs text-primary hover:underline" onClick={() => setShowRaw((v) => !v)}>
            {showRaw ? "ocultar" : "ver"} saída completa
          </button>
          {showRaw && <pre className="mt-2 max-h-80 overflow-auto rounded-md bg-black/60 p-3 font-mono text-[11px] leading-relaxed">{t.Raw}</pre>}
        </div>
      )}
    </div>
  );
}

export default function ClientDetail() {
  const { guid } = useParams();
  const call = useCall();
  const toast = useToast();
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
    if (selected.length === 0) { toast.error("selecione ao menos um domínio"); return; }
    setBusy(true);
    try {
      await call("recon_start", { guid, domains: selected });
      toast.success("Recon iniciado");
      setTimeout(loadRecon, 600);
    } catch (e) { toast.error(e.message || "Falha ao iniciar recon"); }
    finally { setBusy(false); }
  };

  const clientTenants = tenants.filter((t) => (client.Domains || []).includes(t.Domain));

  return (
    <div className="space-y-6">
      <PageHeader
        title={client.Name}
        subtitle={`${(client.Domains || []).length} domínio(s)`}
        actions={<Link to={`/clients/${guid}/edit`}><Button size="sm" variant="outline"><Pencil className="h-4 w-4" /> Editar</Button></Link>}
      />

      <div className="flex gap-1 border-b border-border">
        {TABS.map((t) => (
          <button key={t.id} onClick={() => setTab(t.id)}
            className={cn("px-4 py-2 text-sm font-medium border-b-2 -mb-px transition-colors",
              tab === t.id ? "border-primary text-foreground" : "border-transparent text-muted-foreground hover:text-foreground")}>
            {t.label}
          </button>
        ))}
      </div>

      {tab === "overview" && (
        <div className="grid gap-5 rounded-lg border border-border bg-card p-6 sm:grid-cols-2">
          <Field label="Nome">{client.Name}</Field>
          <Field label="Criado">{fmtDate(client.CreatedAt)}</Field>
          <div className="sm:col-span-2 space-y-1">
            <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">Domínios</div>
            <div className="flex flex-wrap gap-2">
              {(client.Domains || []).map((d) => <span key={d} className="rounded-full bg-muted px-2 py-0.5 text-xs">{d}</span>)}
            </div>
          </div>
        </div>
      )}

      {tab === "recon" && (
        <div className="space-y-6">
          <div className="rounded-lg border border-border bg-card p-5">
            <h2 className="mb-3 font-semibold">Iniciar recon</h2>
            <p className="mb-3 text-sm text-muted-foreground">Escolha um ou mais domínios. O recon extrai as informações do tenant O365.</p>
            <div className="flex flex-wrap gap-3">
              {(client.Domains || []).map((d) => (
                <label key={d} className="flex items-center gap-2 rounded-md border border-border px-3 py-1.5 text-sm">
                  <input type="checkbox" checked={selected.includes(d)} onChange={() => toggle(d)} /> {d}
                </label>
              ))}
            </div>
            <div className="mt-4">
              <Button onClick={startRecon} loading={busy}><PlayCircle className="h-4 w-4" /> Iniciar recon</Button>
            </div>
          </div>

          <div>
            <div className="mb-3 flex items-center justify-between">
              <h2 className="text-lg font-semibold">Execuções</h2>
              <Button size="sm" variant="outline" onClick={loadRecon}><RefreshCw className="h-4 w-4" /> Atualizar</Button>
            </div>
            <Table
              rowKey={(r) => r.run.GUID}
              empty="Nenhuma execução de recon ainda."
              columns={[
                { key: "id", header: "Execução", render: (r) => <code className="text-xs">{r.run.GUID.slice(0, 8)}</code> },
                { key: "status", header: "Status", render: (r) => <Badge status={r.run.Status} /> },
                { key: "domains", header: "Domínios", render: (r) => r.run.TotalJobs },
                { key: "progress", header: "Concluídos", render: (r) => `${r.stats?.completed || 0}/${r.run.TotalJobs}` },
                { key: "created", header: "Início", render: (r) => fmtDate(r.run.CreatedAt) },
                { key: "console", header: "", render: (r) => <Link className="text-primary hover:underline" to={`/console?campaign=${r.run.ID}`} title="Console" onClick={(e) => e.stopPropagation()}><Terminal className="h-4 w-4" /></Link> },
              ]}
              rows={runs}
            />
          </div>

          <div>
            <h2 className="mb-3 text-lg font-semibold">Informações extraídas</h2>
            {clientTenants.length === 0 ? (
              <p className="text-sm text-muted-foreground">Nenhuma informação de tenant ainda. Rode um recon.</p>
            ) : (
              <div className="grid gap-4">
                {clientTenants.map((t) => <TenantCard key={t.ID} t={t} />)}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
