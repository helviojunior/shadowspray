import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useCall } from "lib/ss";
import { PageHeader } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";

export default function PoolNew() {
  const call = useCall();
  const navigate = useNavigate();
  const [f, setF] = useState({ pool_name: "", simultaneous: 3, delay_min_ms: 100, delay_max_ms: 500, use_tor: true, proxy: "" });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  const submit = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try {
      await call("pool_create", {
        pool_name: f.pool_name, simultaneous: Number(f.simultaneous),
        delay_min_ms: Number(f.delay_min_ms), delay_max_ms: Number(f.delay_max_ms),
        use_tor: f.use_tor, proxy: f.proxy,
      });
      navigate("/pools");
    } catch (e2) { setErr(e2.message || "Falha"); }
    finally { setBusy(false); }
  };

  return (
    <div className="space-y-6">
      <PageHeader title="Novo spray pool" subtitle="Política de execução: concorrência, delays, Tor/proxy" />
      <form onSubmit={submit} className="space-y-5">
        {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5"><Label>Nome</Label><Input value={f.pool_name} onChange={(e) => set("pool_name", e.target.value)} required /></div>
          <div className="space-y-1.5"><Label>Containers simultâneos (por host)</Label><Input type="number" value={f.simultaneous} onChange={(e) => set("simultaneous", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>Delay mín. (ms)</Label><Input type="number" value={f.delay_min_ms} onChange={(e) => set("delay_min_ms", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>Delay máx. (ms)</Label><Input type="number" value={f.delay_max_ms} onChange={(e) => set("delay_max_ms", e.target.value)} /></div>
          <div className="space-y-1.5 sm:col-span-2"><Label>Proxy externo (opcional)</Label><Input value={f.proxy} onChange={(e) => set("proxy", e.target.value)} /></div>
        </div>
        <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.use_tor} onChange={(e) => set("use_tor", e.target.checked)} /> Usar Tor</label>
        <div className="flex gap-2">
          <Button type="submit" loading={busy}>Criar pool</Button>
          <Button type="button" variant="outline" onClick={() => navigate("/pools")}>Cancelar</Button>
        </div>
      </form>
    </div>
  );
}
