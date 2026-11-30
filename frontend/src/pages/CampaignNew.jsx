import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useCall } from "lib/ss";
import { PageHeader, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { useI18n } from "i18n";

// O365 tenant recon is a client-level feature (Clients → Recon), not a campaign
// mode, so it is intentionally not offered here.
const MODES = [
  { v: "spray", label: "modeSpray" },
  { v: "user-enum", label: "modeUserEnum" },
];
const PROFILES = [
  { v: "full", label: "profileFull" },
  { v: "python-direto", label: "profileDirect" },
];

function WordlistSelect({ lists, value, onChange }) {
  const { t, tf } = useI18n();
  return (
    <select
      className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm"
      value={value}
      onChange={(e) => onChange(e.target.value)}
    >
      <option value="">{t("campaignNew.noneOption")}</option>
      {(lists || []).map((w) => (
        <option key={w.GUID} value={w.GUID}>
          {w.Name} ({tf("campaignNew.lines", { n: (w.Lines || 0).toLocaleString() })})
        </option>
      ))}
    </select>
  );
}

export default function CampaignNew() {
  const call = useCall();
  const navigate = useNavigate();
  const { t, tf } = useI18n();
  const { data: pools } = useAsync(() => call("pool_list"), []);
  const { data: clients } = useAsync(() => call("client_list"), []);
  const { data: wordlists } = useAsync(() => call("wordlist_list"), []);
  const [f, setF] = useState({
    name: "", client_guid: "", mode: "spray", domain: "", profile: "full", pool_id: 0,
    min_lines: 50, max_lines: 50, user_wordlist: "", pass_wordlist: "", creds_wordlist: "",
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
        user_wordlist: f.user_wordlist, pass_wordlist: f.pass_wordlist, creds_wordlist: f.creds_wordlist,
      });
      navigate(`/campaigns/${res.campaign.GUID}`);
    } catch (e2) {
      setErr(e2.message || t("campaignNew.createError"));
    } finally {
      setBusy(false);
    }
  };

  const isSpray = f.mode !== "tenant-recon";

  return (
    <div className="space-y-6">
      <PageHeader title={t("campaignNew.title")} subtitle={t("campaignNew.subtitle")} />
      <form onSubmit={submit} className="space-y-5">
        {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label>{t("campaignNew.client")}</Label>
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
              <option value="">{t("campaignNew.selectClient")}</option>
              {(clients || []).map((c) => <option key={c.GUID} value={c.GUID}>{c.Name}</option>)}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label>{t("common.name")}</Label>
            <Input value={f.name} onChange={(e) => set("name", e.target.value)} required />
          </div>
          <div className="space-y-1.5">
            <Label>{t("common.domain")}</Label>
            <Input value={f.domain} onChange={(e) => set("domain", e.target.value)} placeholder="empresa.com" />
          </div>
          <div className="space-y-1.5">
            <Label>{t("campaignNew.mode")}</Label>
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.mode} onChange={(e) => set("mode", e.target.value)}>
              {MODES.map((m) => <option key={m.v} value={m.v}>{t(`campaignNew.${m.label}`)}</option>)}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label>{t("campaignNew.profile")}</Label>
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.profile} onChange={(e) => set("profile", e.target.value)}>
              {PROFILES.map((m) => <option key={m.v} value={m.v}>{t(`campaignNew.${m.label}`)}</option>)}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label>{t("campaignNew.pool")}</Label>
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.pool_id} onChange={(e) => set("pool_id", e.target.value)}>
              <option value={0}>{t("campaignNew.poolDefault")}</option>
              {(pools || []).map((p) => <option key={p.GUID} value={p.ID}>{p.Name}</option>)}
            </select>
          </div>
          {isSpray && (
            <div className="grid grid-cols-2 gap-3">
              <div className="space-y-1.5"><Label>{t("campaignNew.minLines")}</Label><Input type="number" value={f.min_lines} onChange={(e) => set("min_lines", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>{t("campaignNew.maxLines")}</Label><Input type="number" value={f.max_lines} onChange={(e) => set("max_lines", e.target.value)} /></div>
            </div>
          )}
        </div>

        {isSpray && (
          <div className="grid gap-4 lg:grid-cols-3">
            <div className="space-y-1.5">
              <Label>{t("campaignNew.userWordlist")}</Label>
              <WordlistSelect lists={wordlists} value={f.user_wordlist} onChange={(v) => set("user_wordlist", v)} />
            </div>
            <div className="space-y-1.5">
              <Label>{t("campaignNew.passWordlist")}</Label>
              <WordlistSelect lists={wordlists} value={f.pass_wordlist} onChange={(v) => set("pass_wordlist", v)} />
            </div>
            <div className="space-y-1.5">
              <Label>{t("campaignNew.credsWordlist")}</Label>
              <WordlistSelect lists={wordlists} value={f.creds_wordlist} onChange={(v) => set("creds_wordlist", v)} />
            </div>
          </div>
        )}
        {isSpray && !(wordlists || []).length && (
          <p className="text-sm text-muted-foreground">
            {t("campaignNew.noWordlists")}<a className="underline" href="/resources/wordlists">{t("campaignNew.noWordlistsLink")}</a>.
          </p>
        )}

        <Button type="submit" loading={busy}>{t("campaignNew.submit")}</Button>
      </form>
    </div>
  );
}
