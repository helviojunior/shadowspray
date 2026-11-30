import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";

export default function HostNew() {
  const call = useCall();
  const { t } = useI18n();
  const navigate = useNavigate();
  const { guid } = useParams();
  const editing = !!guid;
  const [f, setF] = useState({ host_name: "", kind: "remote", endpoint: "", tls_ca: "", tls_cert: "", tls_key: "", enabled: true });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  useEffect(() => {
    if (!editing) return;
    call("host_get", { guid }).then((h) => setF({
      host_name: h.Name, kind: h.Kind, endpoint: h.Endpoint,
      tls_ca: h.TLSCA || "", tls_cert: h.TLSCert || "", tls_key: h.TLSKey || "", enabled: h.Enabled,
    })).catch((e) => setErr(e.message));
  }, [editing, guid, call]);

  const submit = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try { await call(editing ? "host_update" : "host_create", { ...f, guid }); navigate("/hosts"); }
    catch (e2) { setErr(e2.message || t("common.failed")); }
    finally { setBusy(false); }
  };

  return (
    <div className="space-y-6">
      <PageHeader title={editing ? t("hostNew.editTitle") : t("hostNew.newTitle")} subtitle={t("hostNew.subtitle")} />
      <form onSubmit={submit} className="space-y-5">
        {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5"><Label>{t("common.name")}</Label><Input value={f.host_name} onChange={(e) => set("host_name", e.target.value)} required /></div>
          <div className="space-y-1.5">
            <Label>{t("common.type")}</Label>
            <select
              className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm"
              value={f.kind}
              onChange={(e) => {
                const kind = e.target.value;
                // Switching to local clears the endpoint (resolved automatically).
                setF((p) => ({ ...p, kind, endpoint: kind === "local" ? "" : p.endpoint }));
              }}
            >
              <option value="local">{t("hostNew.kindLocal")}</option>
              <option value="remote">{t("hostNew.kindRemote")}</option>
            </select>
          </div>
          <div className="space-y-1.5 sm:col-span-2"><Label>Endpoint</Label><Input value={f.endpoint} onChange={(e) => set("endpoint", e.target.value)} placeholder={f.kind === "local" ? t("hostNew.endpointLocalPlaceholder") : "tcp://10.0.0.5:2376"} /></div>
        </div>
        {f.kind === "remote" && (
          <div className="grid gap-4 lg:grid-cols-3">
            <div className="space-y-1.5"><Label>TLS CA (PEM)</Label><textarea className="h-28 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.tls_ca} onChange={(e) => set("tls_ca", e.target.value)} /></div>
            <div className="space-y-1.5"><Label>TLS cert (PEM)</Label><textarea className="h-28 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.tls_cert} onChange={(e) => set("tls_cert", e.target.value)} /></div>
            <div className="space-y-1.5"><Label>TLS key (PEM)</Label><textarea className="h-28 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" value={f.tls_key} onChange={(e) => set("tls_key", e.target.value)} /></div>
          </div>
        )}
        <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.enabled} onChange={(e) => set("enabled", e.target.checked)} /> {t("common.enabled")}</label>
        <div className="flex gap-2">
          <Button type="submit" loading={busy}>{editing ? t("common.save") : `${t("common.add")} ${t("hostNew.host")}`}</Button>
          <Button type="button" variant="outline" onClick={() => navigate("/hosts")}>{t("common.cancel")}</Button>
        </div>
      </form>
    </div>
  );
}
