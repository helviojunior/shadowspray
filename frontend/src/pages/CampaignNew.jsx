import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useCall } from "lib/ss";
import { PageHeader, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";

const MODES = [
  { v: "spray", label: "Password Spray" },
  { v: "user-enum", label: "Enumeração de usuários" },
  { v: "tenant-recon", label: "Recon de Tenant O365" },
];
const PROFILES = [
  { v: "full", label: "Full (Tor)" },
  { v: "python-direto", label: "Direto (sem Tor)" },
];

function lines(s) {
  return (s || "").split(/\r?\n/).map((x) => x.trim()).filter(Boolean);
}

export default function CampaignNew() {
  const call = useCall();
  const navigate = useNavigate();
  const { data: pools } = useAsync(() => call("pool_list"), []);
  const { data: clients } = useAsync(() => call("client_list"), []);
  const [f, setF] = useState({
    name: "", client_guid: "", mode: "spray", domain: "", profile: "full", pool_id: 0,
    min_lines: 50, max_lines: 50, users: "", passwords: "", creds: "",
  });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  const submit = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try {
      const res = await call("campaign_create", {
        name: f.name, client_guid: f.client_guid, mode: f.mode, domain: f.domain, profile: f.profile,
        pool_id: Number(f.pool_id) || 0, min_lines: Number(f.min_lines), max_lines: Number(f.max_lines),
        users: lines(f.users), passwords: lines(f.passwords), creds: lines(f.creds),
      });
      navigate(`/campaigns/${res.campaign.GUID}`);
    } catch (e2) {
      setErr(e2.message || "Falha ao criar campanha");
    } finally {
      setBusy(false);
    }
  };

  const isSpray = f.mode !== "tenant-recon";

  return (
    <div className="space-y-6">
      <PageHeader title="Nova campanha" subtitle="Configure os alvos e a estratégia de execução" />
      <form onSubmit={submit} className="space-y-5">
        {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label>Cliente</Label>
            <select
              className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm"
              value={f.client_guid}
              onChange={(e) => {
                const guid = e.target.value;
                const c = (clients || []).find((x) => x.GUID === guid);
                setF((p) => ({ ...p, client_guid: guid, domain: p.domain || (c?.Domains?.[0] || "") }));
              }}
              required
            >
              <option value="">Selecione um cliente…</option>
              {(clients || []).map((c) => <option key={c.GUID} value={c.GUID}>{c.Name}</option>)}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label>Nome</Label>
            <Input value={f.name} onChange={(e) => set("name", e.target.value)} required />
          </div>
          <div className="space-y-1.5">
            <Label>Domínio</Label>
            <Input value={f.domain} onChange={(e) => set("domain", e.target.value)} placeholder="empresa.com" />
          </div>
          <div className="space-y-1.5">
            <Label>Modo</Label>
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.mode} onChange={(e) => set("mode", e.target.value)}>
              {MODES.map((m) => <option key={m.v} value={m.v}>{m.label}</option>)}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label>Perfil do container</Label>
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.profile} onChange={(e) => set("profile", e.target.value)}>
              {PROFILES.map((m) => <option key={m.v} value={m.v}>{m.label}</option>)}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label>Pool</Label>
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.pool_id} onChange={(e) => set("pool_id", e.target.value)}>
              <option value={0}>Padrão</option>
              {(pools || []).map((p) => <option key={p.GUID} value={p.ID}>{p.Name}</option>)}
            </select>
          </div>
          {isSpray && (
            <div className="grid grid-cols-2 gap-3">
              <div className="space-y-1.5"><Label>Mín. linhas/docker</Label><Input type="number" value={f.min_lines} onChange={(e) => set("min_lines", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>Máx. linhas/docker</Label><Input type="number" value={f.max_lines} onChange={(e) => set("max_lines", e.target.value)} /></div>
            </div>
          )}
        </div>

        {isSpray && (
          <div className="grid gap-4 lg:grid-cols-3">
            <div className="space-y-1.5">
              <Label>Usuários (um por linha)</Label>
              <textarea className="h-40 w-full rounded-md border border-input bg-background p-3 font-mono text-xs" value={f.users} onChange={(e) => set("users", e.target.value)} placeholder="jdoe&#10;asilva" />
            </div>
            <div className="space-y-1.5">
              <Label>Senhas (uma por linha)</Label>
              <textarea className="h-40 w-full rounded-md border border-input bg-background p-3 font-mono text-xs" value={f.passwords} onChange={(e) => set("passwords", e.target.value)} placeholder="Verao@2025" />
            </div>
            <div className="space-y-1.5">
              <Label>Credenciais email:senha (opcional)</Label>
              <textarea className="h-40 w-full rounded-md border border-input bg-background p-3 font-mono text-xs" value={f.creds} onChange={(e) => set("creds", e.target.value)} placeholder="vip@empresa.com:Senha1" />
            </div>
          </div>
        )}

        <Button type="submit" loading={busy}>Criar campanha</Button>
      </form>
    </div>
  );
}
