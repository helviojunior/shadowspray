import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Plus, Trash2, Pencil, Search, ChevronUp } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Card, CardContent } from "components/ui/card";
import { Switch } from "components/ui/switch";

const EMPTY = {
  pool_name: "", simultaneous: 1, delay_min_ms: 100, delay_max_ms: 500, use_tor: true, proxy: "",
  spray_min_lines: 50, spray_max_lines: 50, enum_min_lines: 50, enum_max_lines: 50,
};

export default function Pools() {
  const call = useCall();
  const { t, tf } = useI18n();
  const navigate = useNavigate();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("pool_list"), []);
  const [f, setF] = useState(EMPTY);
  const [busy, setBusy] = useState(false);
  const [q, setQ] = useState("");
  const [showForm, setShowForm] = useState(false);
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  const create = async (e) => {
    e.preventDefault();
    setBusy(true);
    try {
      await call("pool_create", {
        pool_name: f.pool_name, simultaneous: Number(f.simultaneous),
        delay_min_ms: Number(f.delay_min_ms), delay_max_ms: Number(f.delay_max_ms),
        use_tor: f.use_tor, proxy: f.proxy,
        spray_min_lines: Number(f.spray_min_lines), spray_max_lines: Number(f.spray_max_lines),
        enum_min_lines: Number(f.enum_min_lines), enum_max_lines: Number(f.enum_max_lines),
      });
      setF(EMPTY); setShowForm(false); reload();
    } finally { setBusy(false); }
  };
  const del = async (p) => {
    if (await confirm({ title: tf("pools.confirmRemove", { name: p.Name }), variant: "danger" })) {
      await call("pool_delete", { guid: p.GUID }); reload();
    }
  };
  const list = (data || []).filter((p) => !q || p.Name.toLowerCase().includes(q.toLowerCase()));

  return (
    <div className="space-y-6">
      <PageHeader title={t("pools.title")} subtitle={t("pools.subtitle")} actions={
        <Button size="sm" variant={showForm ? "outline" : "default"} onClick={() => setShowForm((v) => !v)}>
          {showForm ? <ChevronUp className="h-4 w-4" /> : <Plus className="h-4 w-4" />} {showForm ? t("common.close") : t("pools.addPool")}
        </Button>
      } />

      {showForm && (
      <Card>
        <div className="p-6">
          <h2 className="font-semibold">{t("pools.newPool")}</h2>
          <p className="mb-4 text-sm text-muted-foreground">{t("pools.newPoolDesc")}</p>
          <form onSubmit={create} className="space-y-4">
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <div className="space-y-1.5"><Label>{t("common.name")}</Label><Input value={f.pool_name} onChange={(e) => set("pool_name", e.target.value)} required /></div>
              <div className="space-y-1.5"><Label>{t("pools.simultaneousContainers")}</Label><Input type="number" value={f.simultaneous} onChange={(e) => set("simultaneous", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>{t("pools.delayMin")}</Label><Input type="number" value={f.delay_min_ms} onChange={(e) => set("delay_min_ms", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>{t("pools.delayMax")}</Label><Input type="number" value={f.delay_max_ms} onChange={(e) => set("delay_max_ms", e.target.value)} /></div>
              <div className="space-y-1.5 lg:col-span-3"><Label>{t("pools.externalProxy")}</Label><Input value={f.proxy} onChange={(e) => set("proxy", e.target.value)} /></div>
              <label className="flex items-end gap-2 pb-2 text-sm"><Switch checked={f.use_tor} onChange={(v) => set("use_tor", v)} /> {t("pools.useTor")}</label>
            </div>
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
              <div className="space-y-1.5 sm:col-span-2 lg:col-span-4 text-sm font-medium text-muted-foreground">{t("pools.linesSpray")}</div>
              <div className="space-y-1.5"><Label>{t("pools.sprayMin")}</Label><Input type="number" value={f.spray_min_lines} onChange={(e) => set("spray_min_lines", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>{t("pools.sprayMax")}</Label><Input type="number" value={f.spray_max_lines} onChange={(e) => set("spray_max_lines", e.target.value)} /></div>
              <div className="space-y-1.5 sm:col-span-2 lg:col-span-4 text-sm font-medium text-muted-foreground">{t("pools.linesEnum")}</div>
              <div className="space-y-1.5"><Label>{t("pools.enumMin")}</Label><Input type="number" value={f.enum_min_lines} onChange={(e) => set("enum_min_lines", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>{t("pools.enumMax")}</Label><Input type="number" value={f.enum_max_lines} onChange={(e) => set("enum_max_lines", e.target.value)} /></div>
            </div>
            <Button type="submit" loading={busy}><Plus className="h-4 w-4" /> {t("pools.addPool")}</Button>
          </form>
        </div>
      </Card>
      )}

      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 p-6 pb-3">
          <div><h2 className="font-semibold">{t("pools.registered")}</h2><p className="text-sm text-muted-foreground">{tf("pools.inSystem", { n: (data || []).length })}</p></div>
          <div className="relative w-full max-w-xs">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input className="pl-9" placeholder={t("common.searchByName")} value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
        </div>
        <CardContent>
          {loading ? <Spinner /> : (
            <Table
              rowKey={(p) => p.GUID}
              onRowClick={(p) => navigate(`/pools/${p.GUID}/edit`)}
              empty={t("pools.empty")}
              columns={[
                { key: "name", header: t("common.name"), render: (p) => <span className="font-medium">{p.Name}</span> },
                { key: "sim", header: t("pools.simultaneous"), render: (p) => p.Simultaneous },
                { key: "delay", header: t("pools.delay"), render: (p) => `${p.DelayMinMS}–${p.DelayMaxMS}` },
                { key: "tor", header: t("pools.tor"), render: (p) => (p.UseTor ? t("common.yes") : t("common.no")) },
                { key: "proxy", header: t("pools.proxy"), render: (p) => p.Proxy || "—" },
                { key: "act", header: "", render: (p) => (
                  <div className="flex gap-2" onClick={(e) => e.stopPropagation()}>
                    <button className="text-foreground/70 hover:text-foreground" onClick={() => navigate(`/pools/${p.GUID}/edit`)} title={t("common.edit")}><Pencil className="h-4 w-4" /></button>
                    <button className="text-red-500 hover:underline" onClick={() => del(p)} title={t("common.remove")}><Trash2 className="h-4 w-4" /></button>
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
