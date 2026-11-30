import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Plus, Activity, Search } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Card, CardContent } from "components/ui/card";

const EMPTY = { host_name: "", kind: "local", endpoint: "", tls_ca: "", tls_cert: "", tls_key: "", enabled: true };

export default function Hosts() {
  const call = useCall();
  const navigate = useNavigate();
  const { data, loading, reload } = useAsync(() => call("host_list"), []);
  const [f, setF] = useState(EMPTY);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  const create = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try { await call("host_create", f); setF(EMPTY); reload(); }
    catch (e2) { setErr(e2.message || "Falha"); }
    finally { setBusy(false); }
  };
  const check = async (guid) => { await call("host_check", { guid }); setTimeout(reload, 1500); };
  const list = (data || []).filter((h) => !q || h.Name.toLowerCase().includes(q.toLowerCase()) || (h.Endpoint || "").includes(q));

  return (
    <div className="space-y-6">
      <PageHeader title="Docker" subtitle="Hosts Docker — abra um host para ver status e gerenciar imagens" />

      <Card>
        <div className="p-6">
          <h2 className="font-semibold">Novo Host</h2>
          <p className="mb-4 text-sm text-muted-foreground">Local (socket/DOCKER_HOST) ou remoto (tcp/http + mTLS)</p>
          <form onSubmit={create} className="space-y-4">
            {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <div className="space-y-1.5"><Label>Nome do Host</Label><Input value={f.host_name} onChange={(e) => set("host_name", e.target.value)} placeholder="docker-01" required /></div>
              <div className="space-y-1.5">
                <Label>Tipo</Label>
                <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.kind}
                  onChange={(e) => { const kind = e.target.value; setF((p) => ({ ...p, kind, endpoint: kind === "local" ? "" : p.endpoint })); }}>
                  <option value="local">Local (socket / DOCKER_HOST)</option>
                  <option value="remote">Remoto (tcp/http)</option>
                </select>
              </div>
              <div className="space-y-1.5"><Label>Endpoint</Label><Input value={f.endpoint} onChange={(e) => set("endpoint", e.target.value)} placeholder={f.kind === "local" ? "(em branco = socket/DOCKER_HOST)" : "tcp://10.0.0.5:2376"} /></div>
            </div>
            {f.kind === "remote" && (
              <div className="grid gap-4 lg:grid-cols-3">
                <div className="space-y-1.5"><Label>TLS CA (PEM)</Label><textarea className="h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.tls_ca} onChange={(e) => set("tls_ca", e.target.value)} /></div>
                <div className="space-y-1.5"><Label>TLS cert (PEM)</Label><textarea className="h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.tls_cert} onChange={(e) => set("tls_cert", e.target.value)} /></div>
                <div className="space-y-1.5"><Label>TLS key (PEM)</Label><textarea className="h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.tls_key} onChange={(e) => set("tls_key", e.target.value)} /></div>
              </div>
            )}
            <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.enabled} onChange={(e) => set("enabled", e.target.checked)} /> Habilitado</label>
            <Button type="submit" loading={busy}><Plus className="h-4 w-4" /> Adicionar Host</Button>
          </form>
        </div>
      </Card>

      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 p-6 pb-3">
          <div><h2 className="font-semibold">Hosts Cadastrados</h2><p className="text-sm text-muted-foreground">{(data || []).length} host(s) no sistema</p></div>
          <div className="relative w-full max-w-xs">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input className="pl-9" placeholder="Buscar por nome ou IP…" value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
        </div>
        <CardContent>
          {loading ? <Spinner /> : (
            <Table
              rowKey={(h) => h.GUID}
              onRowClick={(h) => navigate(`/hosts/${h.GUID}`)}
              empty="Nenhum host cadastrado"
              columns={[
                { key: "name", header: "Nome", render: (h) => <span className="font-medium">{h.Name}</span> },
                { key: "kind", header: "Tipo", render: (h) => h.Kind },
                { key: "endpoint", header: "Endpoint", render: (h) => <code className="text-xs">{h.Endpoint || "(DOCKER_HOST/socket)"}</code> },
                { key: "status", header: "Status", render: (h) => <Badge status={h.Status} /> },
                { key: "image", header: "Imagem", render: (h) => (h.ImageReady ? "pronta" : "—") },
                { key: "ver", header: "Docker", render: (h) => h.Version || "—" },
                { key: "check", header: "Último check", render: (h) => fmtDate(h.LastCheck) },
                { key: "act", header: "", render: (h) => (
                  <div onClick={(e) => e.stopPropagation()}>
                    <button className="text-blue-500 hover:underline" onClick={() => check(h.GUID)} title="Checar"><Activity className="h-4 w-4" /></button>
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
