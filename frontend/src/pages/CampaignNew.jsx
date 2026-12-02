import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { X, Loader2, ClipboardCheck } from "lucide-react";
import { useCall } from "lib/ss";
import { PageHeader, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Switch } from "components/ui/switch";
import { useI18n } from "i18n";

// O365 tenant recon is a client-level feature (Clients → Recon), not a campaign
// mode, so it is intentionally not offered here.
const MODES = [
  { v: "spray", label: "modeSpray" },
  { v: "credential", label: "modeCredential" },
  { v: "user-enum", label: "modeUserEnum" },
];
const PROFILES = [
  { v: "full", label: "profileFull" },
  { v: "python-direto", label: "profileDirect" },
];
// User-enumeration techniques (TrevorSpray -ue).
const ENUM_METHODS = ["onedrive", "teams_photo", "seamless_sso"];

// Multi-select autocomplete: filter by typing, pick one or more wordlists
// (shown as chips). `lists` is already filtered by the relevant kind.
function MultiWordlistSelect({ lists, value, onChange, placeholder }) {
  const { tf } = useI18n();
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  const ref = useRef(null);
  useEffect(() => {
    const h = (e) => { if (ref.current && !ref.current.contains(e.target)) setOpen(false); };
    document.addEventListener("mousedown", h);
    return () => document.removeEventListener("mousedown", h);
  }, []);
  const byGuid = (g) => (lists || []).find((w) => w.GUID === g);
  const selected = value.map(byGuid).filter(Boolean);
  const matches = (lists || []).filter((w) => !value.includes(w.GUID) && w.Name.toLowerCase().includes(q.toLowerCase()));
  const add = (g) => { onChange([...value, g]); setQ(""); };
  const remove = (g) => onChange(value.filter((x) => x !== g));

  return (
    <div className="relative" ref={ref}>
      <div className="flex min-h-10 flex-wrap items-center gap-1.5 rounded-md border border-input bg-background px-2 py-1.5" onClick={() => setOpen(true)}>
        {selected.map((w) => (
          <span key={w.GUID} className="inline-flex items-center gap-1 rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">
            {w.Name}
            <button type="button" onClick={(e) => { e.stopPropagation(); remove(w.GUID); }}><X className="h-3 w-3" /></button>
          </span>
        ))}
        <input
          className="min-w-[90px] flex-1 bg-transparent text-sm outline-none"
          value={q}
          onChange={(e) => { setQ(e.target.value); setOpen(true); }}
          onFocus={() => setOpen(true)}
          placeholder={selected.length ? "" : placeholder}
        />
      </div>
      {open && matches.length > 0 && (
        <div className="absolute z-20 mt-1 max-h-56 w-full overflow-auto rounded-md border border-border bg-card p-1 shadow-xl">
          {matches.map((w) => (
            <button
              type="button"
              key={w.GUID}
              onClick={() => add(w.GUID)}
              className="flex w-full items-center justify-between gap-2 rounded px-2.5 py-1.5 text-left text-sm hover:bg-muted"
            >
              <span>{w.Name}</span>
              <span className="text-xs text-muted-foreground">{tf("campaignNew.lines", { n: (w.Lines || 0).toLocaleString() })}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

export default function CampaignNew() {
  const call = useCall();
  const navigate = useNavigate();
  const { t } = useI18n();
  const { data: pools } = useAsync(() => call("pool_list"), []);
  const { data: clients } = useAsync(() => call("client_list"), []);
  const { data: wordlists } = useAsync(() => call("wordlist_list"), []);
  const [f, setF] = useState({
    name: "", client_guid: "", mode: "spray", domain: "", force_domain: false, profile: "full", pool_id: "",
    method: "onedrive", user_wordlists: [], pass_wordlists: [], creds_wordlists: [],
  });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  // "Verificar": a backend dry run of the dedup, shown in a card below. The
  // "Criar campanha" button stays disabled until a verify confirms there is
  // something to run; any form edit invalidates it (see the effect below).
  const [verifying, setVerifying] = useState(false);
  const [verifyRes, setVerifyRes] = useState(null);
  const [verifyErr, setVerifyErr] = useState("");
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  // Any change to the form invalidates a prior verification.
  useEffect(() => { setVerifyRes(null); setVerifyErr(""); }, [f]);

  // The payload shared by verify and create (name is only required to create).
  const payload = () => ({
    name: f.name, client_guid: f.client_guid, mode: f.mode, domain: f.domain, force_domain: f.force_domain, profile: f.profile,
    pool_id: Number(f.pool_id) || 0,
    method: f.mode === "user-enum" ? f.method : "",
    user_wordlists: f.mode === "credential" ? [] : f.user_wordlists,
    pass_wordlists: f.mode === "spray" ? f.pass_wordlists : [],
    creds_wordlists: f.mode === "credential" ? f.creds_wordlists : [],
  });

  const verify = async () => {
    setVerifying(true); setVerifyErr(""); setVerifyRes(null);
    try {
      setVerifyRes(await call("campaign_verify", payload()));
    } catch (e2) {
      setVerifyErr(e2.message || t("campaignNew.verifyError"));
    } finally {
      setVerifying(false);
    }
  };

  const canCreate = !!verifyRes && (verifyRes.will_test || 0) > 0;

  const submit = async (e) => {
    e.preventDefault();
    if (!canCreate) return;
    setBusy(true); setErr("");
    try {
      const res = await call("campaign_create", payload());
      navigate(`/campaigns/${res.campaign.GUID}`);
    } catch (e2) {
      setErr(e2.message || t("campaignNew.createError"));
    } finally {
      setBusy(false);
    }
  };

  // Wordlist filter is conditioned on the campaign mode: user enumeration uses
  // only user wordlists; password spray uses user + password wordlists.
  const userLists = (wordlists || []).filter((w) => !w.Kind || w.Kind === "users");
  const passLists = (wordlists || []).filter((w) => w.Kind === "passwords");
  const credsLists = (wordlists || []).filter((w) => w.Kind === "creds");
  const noWordlists = !(wordlists || []).length;
  const clientDomains = ((clients || []).find((c) => c.GUID === f.client_guid)?.Domains) || [];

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
                setF((p) => ({ ...p, client_guid: guid, domain: c?.Domains?.[0] || "" }));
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
            <select
              className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm disabled:opacity-50"
              value={f.domain}
              onChange={(e) => set("domain", e.target.value)}
              disabled={!clientDomains.length}
              required
            >
              {!clientDomains.length && <option value="">{t("campaignNew.selectClientFirst")}</option>}
              {clientDomains.length > 1 && <option value="*">{t("campaignNew.allDomains")}</option>}
              {clientDomains.map((d) => <option key={d} value={d}>{d}</option>)}
            </select>
            <div className="flex items-center gap-2.5 pt-1.5" title={t("campaignNew.forceDomainHint")}>
              <Switch checked={f.force_domain} onChange={(v) => set("force_domain", v)} ariaLabel={t("campaignNew.forceDomain")} />
              <span className="text-sm text-muted-foreground">{t("campaignNew.forceDomain")}</span>
            </div>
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
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.pool_id} onChange={(e) => set("pool_id", e.target.value)} required>
              <option value="">{t("campaignNew.selectPool")}</option>
              {(pools || []).map((p) => <option key={p.GUID} value={p.ID}>{p.Name}</option>)}
            </select>
          </div>
          {f.mode === "user-enum" && (
            <div className="space-y-1.5">
              <Label>{t("campaignNew.enumMethod")}</Label>
              <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.method} onChange={(e) => set("method", e.target.value)}>
                {ENUM_METHODS.map((m) => <option key={m} value={m}>{m}</option>)}
              </select>
            </div>
          )}
        </div>

        <div className="grid gap-4 lg:grid-cols-2">
          {f.mode === "credential" ? (
            <div className="space-y-1.5">
              <Label>{t("campaignNew.credsWordlists")}</Label>
              <MultiWordlistSelect lists={credsLists} value={f.creds_wordlists} onChange={(v) => set("creds_wordlists", v)} placeholder={t("campaignNew.wordlistPlaceholder")} />
            </div>
          ) : (
            <div className="space-y-1.5">
              <Label>{t("campaignNew.usersWordlists")}</Label>
              <MultiWordlistSelect lists={userLists} value={f.user_wordlists} onChange={(v) => set("user_wordlists", v)} placeholder={t("campaignNew.wordlistPlaceholder")} />
            </div>
          )}
          {f.mode === "spray" && (
            <div className="space-y-1.5">
              <Label>{t("campaignNew.passwordsWordlists")}</Label>
              <MultiWordlistSelect lists={passLists} value={f.pass_wordlists} onChange={(v) => set("pass_wordlists", v)} placeholder={t("campaignNew.wordlistPlaceholder")} />
            </div>
          )}
        </div>
        {noWordlists && (
          <p className="text-sm text-muted-foreground">
            {t("campaignNew.noWordlists")}<a className="underline" href="/resources/wordlists">{t("campaignNew.noWordlistsLink")}</a>.
          </p>
        )}

        <div className="flex flex-wrap items-center gap-3">
          <Button type="button" variant="outline" onClick={verify} loading={verifying} disabled={verifying}>
            {t("campaignNew.verify")}
          </Button>
          <Button type="submit" loading={busy} disabled={busy || !canCreate}>{t("campaignNew.submit")}</Button>
          {!canCreate && !verifyRes && !verifying && (
            <span className="text-sm text-muted-foreground">{t("campaignNew.verifyHint")}</span>
          )}
        </div>

        {/* Verification result — mirrors the Docker test console card. */}
        {(verifying || verifyRes || verifyErr) && (
          <div className="rounded-lg border border-border bg-card">
            <div className="flex items-center justify-between border-b border-border px-4 py-2.5">
              <div className="flex items-center gap-2 text-sm font-medium">
                <ClipboardCheck className="h-4 w-4" />
                {t("campaignNew.verifyResult")}
                {verifying && <Loader2 className="h-3.5 w-3.5 animate-spin text-muted-foreground" />}
              </div>
              {(verifyRes || verifyErr) && !verifying && (
                <button type="button" className="text-muted-foreground hover:text-foreground" onClick={() => { setVerifyRes(null); setVerifyErr(""); }}>
                  {t("common.close")}
                </button>
              )}
            </div>
            <div className="p-4">
              {verifyErr ? (
                <p className="text-sm text-red-400">{verifyErr}</p>
              ) : verifying ? (
                <p className="text-sm text-muted-foreground">{t("campaignNew.verifying")}</p>
              ) : verifyRes ? (
                <div className="space-y-3">
                  <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                    <div className="rounded-md border border-emerald-500/30 bg-emerald-500/5 px-3 py-2">
                      <div className="text-2xl font-semibold text-emerald-400">{verifyRes.will_test || 0}</div>
                      <div className="text-xs text-muted-foreground">{t("campaignNew.statWillTest")}</div>
                    </div>
                    {(verifyRes.mode === "user-enum"
                      ? [
                          { label: t("campaignNew.statTotal"), value: verifyRes.total || 0 },
                          { label: t("campaignNew.statRemovedDedup"), value: verifyRes.removed_dedup || 0 },
                        ]
                      : [
                          { label: t("campaignNew.statRemovedGate"), value: verifyRes.removed_gate || 0 },
                          { label: t("campaignNew.statRemovedLocked"), value: verifyRes.removed_locked || 0 },
                          { label: t("campaignNew.statAlreadyFound"), value: verifyRes.already_found || 0 },
                          { label: t("campaignNew.statAlreadyTested"), value: verifyRes.already_tested || 0 },
                        ]
                    ).map((s) => (
                      <div key={s.label} className="rounded-md border border-border bg-background px-3 py-2">
                        <div className="text-2xl font-semibold">{s.value}</div>
                        <div className="text-xs text-muted-foreground">{s.label}</div>
                      </div>
                    ))}
                  </div>
                  {(verifyRes.will_test || 0) === 0 && (
                    <p className="text-sm text-amber-400">{t("campaignNew.verifyEmpty")}</p>
                  )}
                </div>
              ) : null}
            </div>
          </div>
        )}
      </form>
    </div>
  );
}
