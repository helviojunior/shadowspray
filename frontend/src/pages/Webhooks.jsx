import { useState } from "react";
import { Plus, Trash2, Send, X } from "lucide-react";
import { useCall } from "lib/ss";
import { PageHeader, Table, Spinner, Badge, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Modal } from "components/ui/modal";

const CTYPES = ["application/json", "application/x-www-form-urlencoded", "custom"];

export default function Webhooks() {
  const call = useCall();
  const { data, loading, reload } = useAsync(() => call("webhook_list"), []);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [testResult, setTestResult] = useState(null);
  const empty = {
    webhook_name: "", url: "", method: "POST", content_type: "application/json",
    body_template: '{"user":"{username}","pass":"{password}"}', enabled: true,
    event: "credential_found", recipients: [], headers: [],
  };
  const [f, setF] = useState(empty);
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));
  const [rcpt, setRcpt] = useState("");

  const addRcpt = () => { if (rcpt.trim()) { set("recipients", [...f.recipients, rcpt.trim()]); setRcpt(""); } };
  const addHeader = () => set("headers", [...f.headers, { key: "", value: "", secret: false }]);
  const setHeader = (i, k, v) => set("headers", f.headers.map((h, j) => (j === i ? { ...h, [k]: v } : h)));

  const create = async () => {
    setBusy(true);
    try { await call("webhook_create", f); setOpen(false); setF(empty); reload(); }
    finally { setBusy(false); }
  };
  const del = async (guid) => { await call("webhook_delete", { guid }); reload(); };
  const test = async (guid) => { setTestResult(await call("webhook_test", { guid })); };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Webhooks"
        subtitle="Alerta sistemas externos quando uma credencial é encontrada"
        actions={<Button size="sm" onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Novo webhook</Button>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(w) => w.GUID}
          empty="Nenhum webhook."
          columns={[
            { key: "name", header: "Nome", render: (w) => <span className="font-medium">{w.Name}</span> },
            { key: "enabled", header: "", render: (w) => <Badge status={w.Enabled ? "healthy" : "unknown"}>{w.Enabled ? "ativo" : "inativo"}</Badge> },
            { key: "url", header: "URL", render: (w) => <span className="block max-w-xs truncate font-mono text-xs">{w.URL}</span> },
            { key: "ct", header: "Tipo", render: (w) => w.ContentType },
            { key: "rcpt", header: "Destinatários", render: (w) => (w.Recipients || []).length || "—" },
            {
              key: "act", header: "", render: (w) => (
                <div className="flex gap-2">
                  <button className="text-primary hover:underline" onClick={() => test(w.GUID)} title="Testar"><Send className="h-4 w-4" /></button>
                  <button className="text-red-500 hover:underline" onClick={() => del(w.GUID)} title="Remover"><Trash2 className="h-4 w-4" /></button>
                </div>
              ),
            },
          ]}
          rows={data || []}
        />
      )}

      <Modal open={!!testResult} onClose={() => setTestResult(null)} title="Resultado do teste" size="lg">
        <pre className="max-h-80 overflow-auto rounded-md bg-muted p-3 text-left font-mono text-xs">{JSON.stringify(testResult, null, 2)}</pre>
      </Modal>

      <Modal open={open} onClose={() => setOpen(false)} title="Novo webhook" size="xl">
        <div className="space-y-3 text-left">
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5"><Label>Nome</Label><Input value={f.webhook_name} onChange={(e) => set("webhook_name", e.target.value)} /></div>
            <div className="space-y-1.5"><Label>URL</Label><Input value={f.url} onChange={(e) => set("url", e.target.value)} placeholder="https://hooks.exemplo/..." /></div>
            <div className="space-y-1.5">
              <Label>Método</Label>
              <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.method} onChange={(e) => set("method", e.target.value)}>
                {["POST", "PUT", "GET"].map((m) => <option key={m}>{m}</option>)}
              </select>
            </div>
            <div className="space-y-1.5">
              <Label>Tipo de POST</Label>
              <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.content_type} onChange={(e) => set("content_type", e.target.value)}>
                {CTYPES.map((c) => <option key={c}>{c}</option>)}
              </select>
            </div>
            <div className="space-y-1.5">
              <Label>Evento</Label>
              <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.event} onChange={(e) => set("event", e.target.value)}>
                <option value="credential_found">Credencial encontrada</option>
                <option value="campaign_completed">Campanha concluída</option>
              </select>
            </div>
          </div>

          <div className="space-y-1.5">
            <Label>Corpo (variáveis: {"{username} {password} {domain} {ip} {campaign} {recipient}"})</Label>
            <textarea className="h-24 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.body_template} onChange={(e) => set("body_template", e.target.value)} />
          </div>

          <div className="space-y-1.5">
            <Label>Destinatários (chips)</Label>
            <div className="flex flex-wrap gap-2">
              {f.recipients.map((r, i) => (
                <span key={i} className="inline-flex items-center gap-1 rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">
                  {r}<button onClick={() => set("recipients", f.recipients.filter((_, j) => j !== i))}><X className="h-3 w-3" /></button>
                </span>
              ))}
            </div>
            <div className="flex gap-2">
              <Input value={rcpt} onChange={(e) => setRcpt(e.target.value)} onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), addRcpt())} placeholder="ex.: 5541999990000 ou canal" />
              <Button type="button" variant="outline" onClick={addRcpt}>Adicionar</Button>
            </div>
          </div>

          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <Label>Headers customizados</Label>
              <Button type="button" size="sm" variant="outline" onClick={addHeader}><Plus className="h-3 w-3" /> Header</Button>
            </div>
            {f.headers.map((h, i) => (
              <div key={i} className="flex items-center gap-2">
                <Input className="flex-1" placeholder="Chave (ex.: Authorization)" value={h.key} onChange={(e) => setHeader(i, "key", e.target.value)} />
                <Input className="flex-1" placeholder="Valor" value={h.value} onChange={(e) => setHeader(i, "value", e.target.value)} />
                <label className="flex items-center gap-1 text-xs text-muted-foreground"><input type="checkbox" checked={h.secret} onChange={(e) => setHeader(i, "secret", e.target.checked)} /> secret</label>
                <button onClick={() => set("headers", f.headers.filter((_, j) => j !== i))}><X className="h-4 w-4 text-red-500" /></button>
              </div>
            ))}
          </div>

          <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.enabled} onChange={(e) => set("enabled", e.target.checked)} /> Habilitado</label>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={() => setOpen(false)}>Cancelar</Button>
            <Button loading={busy} onClick={create}>Criar</Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
