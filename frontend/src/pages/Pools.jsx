import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Plus, Trash2, Pencil, Search } from "lucide-react";
import { useCall } from "lib/ss";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Card, CardContent } from "components/ui/card";

const EMPTY = { pool_name: "", simultaneous: 3, delay_min_ms: 100, delay_max_ms: 500, use_tor: true, proxy: "" };

export default function Pools() {
  const call = useCall();
  const navigate = useNavigate();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("pool_list"), []);
  const [f, setF] = useState(EMPTY);
  const [busy, setBusy] = useState(false);
  const [q, setQ] = useState("");
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  const create = async (e) => {
    e.preventDefault();
    setBusy(true);
    try {
      await call("pool_create", {
        pool_name: f.pool_name, simultaneous: Number(f.simultaneous),
        delay_min_ms: Number(f.delay_min_ms), delay_max_ms: Number(f.delay_max_ms),
        use_tor: f.use_tor, proxy: f.proxy,
      });
      setF(EMPTY); reload();
    } finally { setBusy(false); }
  };
  const del = async (p) => {
    if (await confirm({ title: `Remover o pool “${p.Name}”?`, variant: "danger" })) {
      await call("pool_delete", { guid: p.GUID }); reload();
    }
  };
  const list = (data || []).filter((p) => !q || p.Name.toLowerCase().includes(q.toLowerCase()));

  return (
    <div className="space-y-6">
      <PageHeader title="Spray Pools" subtitle="Política de execução: concorrência, delays, Tor/proxy" />

      <Card>
        <div className="p-6">
          <h2 className="font-semibold">Novo Pool</h2>
          <p className="mb-4 text-sm text-muted-foreground">Defina concorrência, delays e rotação de IP</p>
          <form onSubmit={create} className="space-y-4">
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <div className="space-y-1.5"><Label>Nome</Label><Input value={f.pool_name} onChange={(e) => set("pool_name", e.target.value)} required /></div>
              <div className="space-y-1.5"><Label>Containers simultâneos</Label><Input type="number" value={f.simultaneous} onChange={(e) => set("simultaneous", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>Delay mín. (ms)</Label><Input type="number" value={f.delay_min_ms} onChange={(e) => set("delay_min_ms", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>Delay máx. (ms)</Label><Input type="number" value={f.delay_max_ms} onChange={(e) => set("delay_max_ms", e.target.value)} /></div>
              <div className="space-y-1.5 lg:col-span-3"><Label>Proxy externo (opcional)</Label><Input value={f.proxy} onChange={(e) => set("proxy", e.target.value)} /></div>
              <label className="flex items-end gap-2 pb-2 text-sm"><input type="checkbox" checked={f.use_tor} onChange={(e) => set("use_tor", e.target.checked)} /> Usar Tor</label>
            </div>
            <Button type="submit" loading={busy}><Plus className="h-4 w-4" /> Adicionar Pool</Button>
          </form>
        </div>
      </Card>

      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 p-6 pb-3">
          <div><h2 className="font-semibold">Pools Cadastrados</h2><p className="text-sm text-muted-foreground">{(data || []).length} pool(s) no sistema</p></div>
          <div className="relative w-full max-w-xs">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input className="pl-9" placeholder="Buscar por nome…" value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
        </div>
        <CardContent>
          {loading ? <Spinner /> : (
            <Table
              rowKey={(p) => p.GUID}
              onRowClick={(p) => navigate(`/pools/${p.GUID}/edit`)}
              empty="Nenhum pool cadastrado"
              columns={[
                { key: "name", header: "Nome", render: (p) => <span className="font-medium">{p.Name}</span> },
                { key: "sim", header: "Simultâneos", render: (p) => p.Simultaneous },
                { key: "delay", header: "Delay (ms)", render: (p) => `${p.DelayMinMS}–${p.DelayMaxMS}` },
                { key: "tor", header: "Tor", render: (p) => (p.UseTor ? "sim" : "não") },
                { key: "proxy", header: "Proxy", render: (p) => p.Proxy || "—" },
                { key: "act", header: "", render: (p) => (
                  <div className="flex gap-2" onClick={(e) => e.stopPropagation()}>
                    <button className="text-foreground/70 hover:text-foreground" onClick={() => navigate(`/pools/${p.GUID}/edit`)} title="Editar"><Pencil className="h-4 w-4" /></button>
                    <button className="text-red-500 hover:underline" onClick={() => del(p)} title="Remover"><Trash2 className="h-4 w-4" /></button>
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
