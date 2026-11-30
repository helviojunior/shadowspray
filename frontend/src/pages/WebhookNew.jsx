import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Plus, X } from "lucide-react";
import { useCall } from "lib/ss";
import { PageHeader } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";

const CTYPES = ["application/json", "application/x-www-form-urlencoded", "custom"];

export default function WebhookNew() {
  const call = useCall();
  const navigate = useNavigate();
  const { guid } = useParams();
  const editing = !!guid;
  const [f, setF] = useState({
    webhook_name: "", url: "", method: "POST", content_type: "application/json",
    body_template: '{"user":"{username}","pass":"{password}"}', enabled: true,
    event: "credential_found", recipients: [], headers: [],
  });
  const [rcpt, setRcpt] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));
  const addRcpt = () => { if (rcpt.trim()) { set("recipients", [...f.recipients, rcpt.trim()]); setRcpt(""); } };
  const addHeader = () => set("headers", [...f.headers, { key: "", value: "", secret: false }]);
  const setHeader = (i, k, v) => set("headers", f.headers.map((h, j) => (j === i ? { ...h, [k]: v } : h)));

  useEffect(() => {
    if (!editing) return;
    call("webhook_get", { guid }).then((w) => setF({
      webhook_name: w.Name, url: w.URL, method: w.Method, content_type: w.ContentType,
      body_template: w.BodyTemplate || "", enabled: w.Enabled, event: w.Event,
      recipients: w.Recipients || [],
      headers: (w.Headers || []).map((h) => ({ key: h.key, value: h.value, secret: h.secret })),
    })).catch((e) => setErr(e.message));
  }, [editing, guid, call]);

  const submit = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try { await call(editing ? "webhook_update" : "webhook_create", { ...f, guid }); navigate("/webhooks"); }
    catch (e2) { setErr(e2.message || "Falha"); }
    finally { setBusy(false); }
  };

  return (
    <div className="space-y-6">
      <PageHeader title={editing ? "Editar webhook" : "Novo webhook"} subtitle="Alerta externo ao encontrar credencial ou ao concluir a campanha" />
      <form onSubmit={submit} className="space-y-5">
        {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div className="space-y-1.5"><Label>Nome</Label><Input value={f.webhook_name} onChange={(e) => set("webhook_name", e.target.value)} required /></div>
          <div className="space-y-1.5 lg:col-span-3"><Label>URL</Label><Input value={f.url} onChange={(e) => set("url", e.target.value)} placeholder="https://hooks.exemplo/..." required /></div>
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
          <label className="flex items-end gap-2 text-sm pb-2"><input type="checkbox" checked={f.enabled} onChange={(e) => set("enabled", e.target.checked)} /> Habilitado</label>
        </div>

        <div className="space-y-1.5">
          <Label>Corpo (variáveis: {"{username} {password} {domain} {ip} {campaign} {recipient}"})</Label>
          <textarea className="h-28 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.body_template} onChange={(e) => set("body_template", e.target.value)} />
        </div>

        <div className="space-y-2">
          <Label>Destinatários (chips)</Label>
          <div className="flex flex-wrap gap-2">
            {f.recipients.map((r, i) => (
              <span key={i} className="inline-flex items-center gap-1 rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">
                {r}<button type="button" onClick={() => set("recipients", f.recipients.filter((_, j) => j !== i))}><X className="h-3 w-3" /></button>
              </span>
            ))}
          </div>
          <div className="flex gap-2 max-w-xl">
            <Input value={rcpt} onChange={(e) => setRcpt(e.target.value)} onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), addRcpt())} placeholder="ex.: 5541999990000 ou canal" />
            <Button type="button" variant="outline" onClick={addRcpt}>Adicionar</Button>
          </div>
        </div>

        <div className="space-y-2">
          <div className="flex items-center justify-between max-w-2xl">
            <Label>Headers customizados</Label>
            <Button type="button" size="sm" variant="outline" onClick={addHeader}><Plus className="h-3 w-3" /> Header</Button>
          </div>
          {f.headers.map((h, i) => (
            <div key={i} className="flex items-center gap-2 max-w-2xl">
              <Input className="flex-1" placeholder="Chave (ex.: Authorization)" value={h.key} onChange={(e) => setHeader(i, "key", e.target.value)} />
              <Input className="flex-1" placeholder="Valor" value={h.value} onChange={(e) => setHeader(i, "value", e.target.value)} />
              <label className="flex items-center gap-1 text-xs text-muted-foreground"><input type="checkbox" checked={h.secret} onChange={(e) => setHeader(i, "secret", e.target.checked)} /> secret</label>
              <button type="button" onClick={() => set("headers", f.headers.filter((_, j) => j !== i))}><X className="h-4 w-4 text-red-500" /></button>
            </div>
          ))}
        </div>

        <div className="flex gap-2">
          <Button type="submit" loading={busy}>{editing ? "Salvar" : "Criar webhook"}</Button>
          <Button type="button" variant="outline" onClick={() => navigate("/webhooks")}>Cancelar</Button>
        </div>
      </form>
    </div>
  );
}
