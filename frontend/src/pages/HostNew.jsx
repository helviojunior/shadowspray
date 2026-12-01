import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Switch } from "components/ui/switch";

export default function HostNew() {
  const call = useCall();
  const { t } = useI18n();
  const navigate = useNavigate();
  const { guid } = useParams();
  const editing = !!guid;
  const [f, setF] = useState({ host_name: "", kind: "remote", ip: "", port: "2376", tls_ca: "", tls_cert: "", tls_key: "", enabled: true });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));
  const pickPem = (k) => async (e) => { const file = e.target.files?.[0]; if (file) set(k, await file.text()); };

  useEffect(() => {
    if (!editing) return;
    call("host_get", { guid }).then((h) => {
      // Split a "tcp://ip:port" endpoint back into ip + port for editing.
      const m = /^\w+:\/\/([^:/]+)(?::(\d+))?/.exec(h.Endpoint || "");
      setF({
        host_name: h.Name, kind: h.Kind,
        ip: m ? m[1] : "", port: m && m[2] ? m[2] : "2376",
        tls_ca: h.TLSCA || "", tls_cert: h.TLSCert || "", tls_key: h.TLSKey || "", enabled: h.Enabled,
      });
    }).catch((e) => setErr(e.message));
  }, [editing, guid, call]);

  const submit = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try {
      const endpoint = f.kind === "remote" ? `tcp://${f.ip.trim()}:${(f.port || "2376").toString().trim()}` : "";
      await call(editing ? "host_update" : "host_create", {
        guid, host_name: f.host_name, kind: f.kind, endpoint,
        tls_ca: f.tls_ca, tls_cert: f.tls_cert, tls_key: f.tls_key, enabled: f.enabled,
      });
      navigate("/hosts");
    } catch (e2) { setErr(e2.message || t("common.failed")); }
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
              onChange={(e) => set("kind", e.target.value)}
            >
              <option value="local">{t("hostNew.kindLocal")}</option>
              <option value="remote">{t("hostNew.kindRemote")}</option>
            </select>
          </div>
          {f.kind === "local" ? (
            <div className="space-y-1.5 sm:col-span-2"><Label>Endpoint</Label><Input value={t("hostNew.endpointLocalPlaceholder")} disabled /></div>
          ) : (
            <>
              <div className="space-y-1.5"><Label>{t("hosts.ip")}</Label><Input value={f.ip} onChange={(e) => set("ip", e.target.value)} placeholder="10.0.0.5" required /></div>
              <div className="space-y-1.5"><Label>{t("hosts.port")}</Label><Input value={f.port} onChange={(e) => set("port", e.target.value)} placeholder="2376" /></div>
            </>
          )}
        </div>
        {f.kind === "remote" && (
          <div className="space-y-2">
            <p className="text-xs text-muted-foreground">{t("hosts.tlsOptional")}</p>
            <div className="grid gap-4 lg:grid-cols-3">
              <div className="space-y-1.5"><Label>{t("hosts.tlsCa")}</Label><input type="file" accept=".pem,.crt,.cer,.ca" onChange={pickPem("tls_ca")} className="block w-full text-sm" />{f.tls_ca && <span className="text-xs text-emerald-400">✓</span>}</div>
              <div className="space-y-1.5"><Label>{t("hosts.tlsCert")}</Label><input type="file" accept=".pem,.crt,.cer" onChange={pickPem("tls_cert")} className="block w-full text-sm" />{f.tls_cert && <span className="text-xs text-emerald-400">✓</span>}</div>
              <div className="space-y-1.5"><Label>{t("hosts.tlsKey")}</Label><input type="file" accept=".pem,.key" onChange={pickPem("tls_key")} className="block w-full text-sm" />{f.tls_key && <span className="text-xs text-emerald-400">✓</span>}</div>
            </div>
          </div>
        )}
        <label className="flex items-center gap-2 text-sm"><Switch checked={f.enabled} onChange={(v) => set("enabled", v)} /> {t("common.enabled")}</label>
        <div className="flex gap-2">
          <Button type="submit" loading={busy}>{editing ? t("common.save") : `${t("common.add")} ${t("hostNew.host")}`}</Button>
          <Button type="button" variant="outline" onClick={() => navigate("/hosts")}>{t("common.cancel")}</Button>
        </div>
      </form>
    </div>
  );
}
