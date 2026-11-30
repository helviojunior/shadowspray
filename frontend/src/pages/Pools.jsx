import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { useCall } from "lib/ss";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Modal } from "components/ui/modal";

export default function Pools() {
  const call = useCall();
  const { data, loading, reload } = useAsync(() => call("pool_list"), []);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const empty = { pool_name: "", simultaneous: 3, delay_min_ms: 100, delay_max_ms: 500, use_tor: true, proxy: "" };
  const [f, setF] = useState(empty);
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  const create = async () => {
    setBusy(true);
    try {
      await call("pool_create", {
        pool_name: f.pool_name, simultaneous: Number(f.simultaneous),
        delay_min_ms: Number(f.delay_min_ms), delay_max_ms: Number(f.delay_max_ms),
        use_tor: f.use_tor, proxy: f.proxy,
      });
      setOpen(false); setF(empty); reload();
    } finally { setBusy(false); }
  };
  const del = async (guid) => { await call("pool_delete", { guid }); reload(); };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Spray Pools"
        subtitle="Política de execução: concorrência, delays, Tor/proxy"
        actions={<Button size="sm" onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Novo pool</Button>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(p) => p.GUID}
          empty="Nenhum pool."
          columns={[
            { key: "name", header: "Nome", render: (p) => <span className="font-medium">{p.Name}</span> },
            { key: "sim", header: "Simultâneos", render: (p) => p.Simultaneous },
            { key: "delay", header: "Delay (ms)", render: (p) => `${p.DelayMinMS}–${p.DelayMaxMS}` },
            { key: "tor", header: "Tor", render: (p) => (p.UseTor ? "sim" : "não") },
            { key: "proxy", header: "Proxy", render: (p) => p.Proxy || "—" },
            { key: "act", header: "", render: (p) => <button className="text-red-500 hover:underline" onClick={() => del(p.GUID)}><Trash2 className="h-4 w-4" /></button> },
          ]}
          rows={data || []}
        />
      )}

      <Modal open={open} onClose={() => setOpen(false)} title="Novo spray pool" size="md">
        <div className="space-y-3 text-left">
          <div className="space-y-1.5"><Label>Nome</Label><Input value={f.pool_name} onChange={(e) => set("pool_name", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>Containers simultâneos (por host)</Label><Input type="number" value={f.simultaneous} onChange={(e) => set("simultaneous", e.target.value)} /></div>
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1.5"><Label>Delay mín. (ms)</Label><Input type="number" value={f.delay_min_ms} onChange={(e) => set("delay_min_ms", e.target.value)} /></div>
            <div className="space-y-1.5"><Label>Delay máx. (ms)</Label><Input type="number" value={f.delay_max_ms} onChange={(e) => set("delay_max_ms", e.target.value)} /></div>
          </div>
          <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.use_tor} onChange={(e) => set("use_tor", e.target.checked)} /> Usar Tor</label>
          <div className="space-y-1.5"><Label>Proxy externo (opcional)</Label><Input value={f.proxy} onChange={(e) => set("proxy", e.target.value)} /></div>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={() => setOpen(false)}>Cancelar</Button>
            <Button loading={busy} onClick={create}>Criar</Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
