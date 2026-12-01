import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Switch } from "components/ui/switch";

export default function PoolNew() {
  const call = useCall();
  const { t } = useI18n();
  const navigate = useNavigate();
  const { guid } = useParams();
  const editing = !!guid;
  const [f, setF] = useState({
    pool_name: "", simultaneous: 1, delay_min_ms: 100, delay_max_ms: 500, use_tor: true, proxy: "",
    spray_min_lines: 50, spray_max_lines: 50, enum_min_lines: 50, enum_max_lines: 50,
  });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  useEffect(() => {
    if (!editing) return;
    call("pool_get", { guid }).then((p) => setF({
      pool_name: p.Name, simultaneous: p.Simultaneous, delay_min_ms: p.DelayMinMS,
      delay_max_ms: p.DelayMaxMS, use_tor: p.UseTor, proxy: p.Proxy || "",
      spray_min_lines: p.SprayMinLines, spray_max_lines: p.SprayMaxLines,
      enum_min_lines: p.EnumMinLines, enum_max_lines: p.EnumMaxLines,
    })).catch((e) => setErr(e.message));
  }, [editing, guid, call]);

  const submit = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try {
      await call(editing ? "pool_update" : "pool_create", {
        guid, pool_name: f.pool_name, simultaneous: Number(f.simultaneous),
        delay_min_ms: Number(f.delay_min_ms), delay_max_ms: Number(f.delay_max_ms),
        use_tor: f.use_tor, proxy: f.proxy,
        spray_min_lines: Number(f.spray_min_lines), spray_max_lines: Number(f.spray_max_lines),
        enum_min_lines: Number(f.enum_min_lines), enum_max_lines: Number(f.enum_max_lines),
      });
      navigate("/pools");
    } catch (e2) { setErr(e2.message || t("common.failed")); }
    finally { setBusy(false); }
  };

  return (
    <div className="space-y-6">
      <PageHeader title={editing ? t("poolNew.editTitle") : t("poolNew.newTitle")} subtitle={t("poolNew.subtitle")} />
      <form onSubmit={submit} className="space-y-5">
        {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5"><Label>{t("common.name")}</Label><Input value={f.pool_name} onChange={(e) => set("pool_name", e.target.value)} required /></div>
          <div className="space-y-1.5"><Label>{t("poolNew.simultaneousContainers")}</Label><Input type="number" value={f.simultaneous} onChange={(e) => set("simultaneous", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>{t("poolNew.delayMin")}</Label><Input type="number" value={f.delay_min_ms} onChange={(e) => set("delay_min_ms", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>{t("poolNew.delayMax")}</Label><Input type="number" value={f.delay_max_ms} onChange={(e) => set("delay_max_ms", e.target.value)} /></div>
          <div className="space-y-1.5 sm:col-span-2"><Label>{t("poolNew.externalProxy")}</Label><Input value={f.proxy} onChange={(e) => set("proxy", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>{t("pools.sprayMin")}</Label><Input type="number" value={f.spray_min_lines} onChange={(e) => set("spray_min_lines", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>{t("pools.sprayMax")}</Label><Input type="number" value={f.spray_max_lines} onChange={(e) => set("spray_max_lines", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>{t("pools.enumMin")}</Label><Input type="number" value={f.enum_min_lines} onChange={(e) => set("enum_min_lines", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>{t("pools.enumMax")}</Label><Input type="number" value={f.enum_max_lines} onChange={(e) => set("enum_max_lines", e.target.value)} /></div>
        </div>
        <label className="flex items-center gap-2 text-sm"><Switch checked={f.use_tor} onChange={(v) => set("use_tor", v)} /> {t("poolNew.useTor")}</label>
        <div className="flex gap-2">
          <Button type="submit" loading={busy}>{editing ? t("common.save") : t("poolNew.createPool")}</Button>
          <Button type="button" variant="outline" onClick={() => navigate("/pools")}>{t("common.cancel")}</Button>
        </div>
      </form>
    </div>
  );
}
