import { useState } from "react";
import { Plus, Activity, Trash2 } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Modal } from "components/ui/modal";

export default function Hosts() {
  const call = useCall();
  const { data, loading, reload } = useAsync(() => call("host_list"), []);
  const [open, setOpen] = useState(false);
  const [f, setF] = useState({ host_name: "", kind: "remote", endpoint: "", tls_ca: "", tls_cert: "", tls_key: "", enabled: true });
  const [busy, setBusy] = useState(false);
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  const create = async () => {
    setBusy(true);
    try { await call("host_create", f); setOpen(false); setF({ host_name: "", kind: "remote", endpoint: "", tls_ca: "", tls_cert: "", tls_key: "", enabled: true }); reload(); }
    finally { setBusy(false); }
  };
  const check = async (guid) => { await call("host_check", { guid }); setTimeout(reload, 1500); };
  const del = async (guid) => { await call("host_delete", { guid }); reload(); };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Docker Hosts"
        subtitle="Hosts Docker locais e remotos para execução dos containers"
        actions={<Button size="sm" onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Adicionar host</Button>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(h) => h.GUID}
          empty="Nenhum host configurado."
          columns={[
            { key: "name", header: "Nome", render: (h) => <span className="font-medium">{h.Name}</span> },
            { key: "kind", header: "Tipo", render: (h) => h.Kind },
            { key: "endpoint", header: "Endpoint", render: (h) => <code className="text-xs">{h.Endpoint}</code> },
            { key: "status", header: "Status", render: (h) => <Badge status={h.Status} /> },
            { key: "image", header: "Imagem", render: (h) => (h.ImageReady ? "pronta" : "—") },
            { key: "ver", header: "Docker", render: (h) => h.Version || "—" },
            { key: "check", header: "Último check", render: (h) => fmtDate(h.LastCheck) },
            {
              key: "act", header: "", render: (h) => (
                <div className="flex gap-2">
                  <button className="text-primary hover:underline" onClick={() => check(h.GUID)} title="Checar"><Activity className="h-4 w-4" /></button>
                  <button className="text-red-500 hover:underline" onClick={() => del(h.GUID)} title="Remover"><Trash2 className="h-4 w-4" /></button>
                </div>
              ),
            },
          ]}
          rows={data || []}
        />
      )}

      <Modal open={open} onClose={() => setOpen(false)} title="Adicionar Docker host" size="lg">
        <div className="space-y-3 text-left">
          <div className="space-y-1.5"><Label>Nome</Label><Input value={f.host_name} onChange={(e) => set("host_name", e.target.value)} /></div>
          <div className="space-y-1.5">
            <Label>Tipo</Label>
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.kind} onChange={(e) => set("kind", e.target.value)}>
              <option value="local">Local (socket)</option>
              <option value="remote">Remoto (tcp/http)</option>
            </select>
          </div>
          <div className="space-y-1.5"><Label>Endpoint</Label><Input value={f.endpoint} onChange={(e) => set("endpoint", e.target.value)} placeholder={f.kind === "local" ? "unix:///var/run/docker.sock" : "tcp://10.0.0.5:2376"} /></div>
          {f.kind === "remote" && (
            <div className="grid gap-2">
              <textarea className="h-20 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" placeholder="TLS CA (PEM, opcional)" value={f.tls_ca} onChange={(e) => set("tls_ca", e.target.value)} />
              <textarea className="h-20 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" placeholder="TLS cert (PEM, opcional)" value={f.tls_cert} onChange={(e) => set("tls_cert", e.target.value)} />
              <textarea className="h-20 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" placeholder="TLS key (PEM, opcional)" value={f.tls_key} onChange={(e) => set("tls_key", e.target.value)} />
            </div>
          )}
          <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.enabled} onChange={(e) => set("enabled", e.target.checked)} /> Habilitado</label>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={() => setOpen(false)}>Cancelar</Button>
            <Button loading={busy} onClick={create}>Adicionar</Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
