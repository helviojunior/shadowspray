import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { X, Plus } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Switch } from "components/ui/switch";

export default function ClientForm() {
  const call = useCall();
  const { t } = useI18n();
  const navigate = useNavigate();
  const { guid } = useParams();
  const editing = !!guid;
  const [name, setName] = useState("");
  const [domains, setDomains] = useState([]);
  const [dom, setDom] = useState("");
  const [legacyAuth, setLegacyAuth] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!editing) return;
    call("client_get", { guid }).then((c) => { setName(c.Name); setDomains(c.Domains || []); setLegacyAuth(!!c.MFALegacyAuthoritative); }).catch((e) => setErr(e.message));
  }, [editing, guid, call]);

  const addDomain = () => {
    const d = dom.trim().toLowerCase();
    if (d && !domains.includes(d)) setDomains([...domains, d]);
    setDom("");
  };

  const submit = async (e) => {
    e.preventDefault();
    if (domains.length === 0) { setErr(t("clientForm.errNoDomain")); return; }
    setBusy(true); setErr("");
    try {
      await call(editing ? "client_update" : "client_create", { guid, name, domains, mfa_legacy_authoritative: legacyAuth });
      navigate("/clients");
    } catch (e2) { setErr(e2.message || t("common.failed")); }
    finally { setBusy(false); }
  };

  return (
    <div className="space-y-6">
      <PageHeader title={editing ? t("clientForm.editTitle") : t("clientForm.newTitle")} subtitle={t("clientForm.subtitle")} />
      <form onSubmit={submit} className="space-y-5">
        {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
        <div className="space-y-1.5 max-w-xl"><Label>{t("common.name")}</Label><Input value={name} onChange={(e) => setName(e.target.value)} required /></div>
        <div className="space-y-2 max-w-xl">
          <Label>{t("common.domains")}</Label>
          <div className="flex flex-wrap gap-2">
            {domains.map((d) => (
              <span key={d} className="inline-flex items-center gap-1 rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">
                {d}<button type="button" onClick={() => setDomains(domains.filter((x) => x !== d))}><X className="h-3 w-3" /></button>
              </span>
            ))}
          </div>
          <div className="flex gap-2">
            <Input value={dom} onChange={(e) => setDom(e.target.value)} onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), addDomain())} placeholder="empresa.com" />
            <Button type="button" variant="outline" onClick={addDomain}><Plus className="h-4 w-4" /> {t("common.add")}</Button>
          </div>
        </div>
        <div className="space-y-1.5 max-w-xl">
          <label className="flex items-center gap-2 text-sm"><Switch checked={legacyAuth} onChange={setLegacyAuth} /> {t("clientForm.legacyAuthoritative")}</label>
          <p className="text-xs text-muted-foreground">{t("clientForm.legacyAuthoritativeHint")}</p>
        </div>
        <div className="flex gap-2">
          <Button type="submit" loading={busy}>{editing ? t("common.save") : t("clientForm.createClient")}</Button>
          <Button type="button" variant="outline" onClick={() => navigate("/clients")}>{t("common.cancel")}</Button>
        </div>
      </form>
    </div>
  );
}
