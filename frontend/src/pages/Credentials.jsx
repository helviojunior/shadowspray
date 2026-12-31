import { useState, useEffect } from "react";
import { Download, ChevronRight, ChevronDown, Terminal, Info, Search, ShieldAlert, ShieldCheck, ShieldX, ShieldOff, Lock, Minus, HelpCircle, Loader2 } from "lucide-react";
import { useCall, fmtDate, downloadBase64 } from "lib/ss";
import { useI18n } from "i18n";
import { ansiToSpans } from "lib/ansi";
import { PageHeader, Spinner, Badge, Empty, useAsync } from "components/common";
import { Secret, useSecrets, maskSecretsIn } from "contexts/SecretsContext";
import { Button } from "components/ui/button";
import { Switch } from "components/ui/switch";
import { Modal } from "components/ui/modal";
import { Input } from "components/ui/input";

export default function Credentials() {
  const { t, tf } = useI18n();
  const call = useCall();
  const [search, setSearch] = useState(""); // applied query (server-side)
  const [q, setQ] = useState(""); // search box text, applied on submit
  const [open, setOpen] = useState(null); // expanded credential ID
  const [hideFalsePositive, setHideFalsePositive] = useState(true); // on by default
  const [checkAllOpen, setCheckAllOpen] = useState(false);
  const { data, loading, reload } = useAsync(() => call("cred_list", { campaign: 0, search }), [search]);

  const exportAs = async (format) => {
    // Respect the applied filters: free-text search + the "hide false positives" toggle.
    const r = await call("export_valid", { campaign: 0, format, search, include_false_positive: !hideFalsePositive });
    downloadBase64(r.data, r.filename, r.content_type);
  };

  const allRows = data || [];
  const rows = hideFalsePositive ? allRows.filter((c) => !c.FalsePositive) : allRows;
  // While any credential's MFA check is pending/running, poll so its status and
  // the resulting flags refresh without a manual reload.
  const anyChecking = allRows.some((c) => c.MFACheckStatus === "pending" || c.MFACheckStatus === "running");
  useEffect(() => {
    if (!anyChecking) return undefined;
    const id = setInterval(reload, 4000);
    return () => clearInterval(id);
  }, [anyChecking, reload]);

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("credentials.title")}
        subtitle={t("credentials.subtitle")}
        actions={
          <div className="flex items-center gap-4">
            <label className="flex cursor-pointer items-center gap-2 text-sm text-muted-foreground">
              <Switch
                checked={hideFalsePositive}
                onChange={setHideFalsePositive}
                ariaLabel={t("credentials.hideFalsePositive")}
              />
              {t("credentials.hideFalsePositive")}
            </label>
            <div className="flex gap-2">
              <Button size="sm" variant="outline" onClick={() => setCheckAllOpen(true)}><ShieldCheck className="h-4 w-4" /> {t("credentials.checkMfaAll")}</Button>
              <Button size="sm" variant="outline" onClick={() => exportAs("xlsx")}><Download className="h-4 w-4" /> XLSX</Button>
              <Button size="sm" variant="outline" onClick={() => exportAs("csv")}><Download className="h-4 w-4" /> CSV</Button>
            </div>
          </div>
        }
      />
      <CheckAllModal
        open={checkAllOpen}
        onClose={() => setCheckAllOpen(false)}
        onDone={reload}
        call={call}
        t={t}
        tf={tf}
      />
      <form
        className="flex items-center gap-2"
        onSubmit={(e) => { e.preventDefault(); setSearch(q.trim()); }}
      >
        <div className="relative flex-1">
          <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            className="pl-9"
            placeholder={t("credentials.searchPlaceholder")}
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
        </div>
        {search && (
          <Button type="button" variant="ghost" size="sm" onClick={() => { setQ(""); setSearch(""); }}>
            {t("credentials.clearSearch")}
          </Button>
        )}
        <Button type="submit" size="sm" variant="outline"><Search className="h-4 w-4" /> {t("credentials.searchBtn")}</Button>
      </form>
      {loading && !data ? <Spinner /> : rows.length === 0 ? <Empty>{search ? t("credentials.noSearchResults") : t("credentials.empty")}</Empty> : (
        <div className="overflow-x-auto rounded-lg border border-border">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border bg-muted/40 text-left text-xs uppercase tracking-wide text-muted-foreground">
                <th className="w-8 px-3 py-2"></th>
                <th className="px-3 py-2 font-medium">{t("credentials.user")}</th>
                <th className="px-3 py-2 font-medium">{t("credentials.password")}</th>
                <th className="px-3 py-2 font-medium">IP</th>
                <th className="px-3 py-2 font-medium">{t("common.date")}</th>
                <th className="px-3 py-2 font-medium text-center">{t("common.status")}</th>
                <th className="px-3 py-2 font-medium text-right">{t("credentials.actions")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((c) => (
                <CredRow key={c.ID} c={c} expanded={open === c.ID} onToggle={() => setOpen(open === c.ID ? null : c.ID)} t={t} call={call} reload={reload} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

// CheckAllModal picks a pool and starts an MFA check for every not-yet-verified
// credential. The pool only sets how many checks run at once (its Simultaneous
// value); each check still follows its own campaign's host/Tor settings.
function CheckAllModal({ open, onClose, onDone, call, t, tf }) {
  const [pools, setPools] = useState([]);
  const [poolId, setPoolId] = useState(0);
  const [loading, setLoading] = useState(false);
  const [starting, setStarting] = useState(false);

  useEffect(() => {
    if (!open) return undefined;
    let alive = true;
    setLoading(true);
    call("pool_list")
      .then((ps) => {
        if (!alive) return;
        const list = ps || [];
        setPools(list);
        setPoolId((cur) => cur || (list[0] ? list[0].ID : 0));
      })
      .catch(() => alive && setPools([]))
      .finally(() => alive && setLoading(false));
    return () => { alive = false; };
  }, [open, call]);

  const start = async () => {
    if (!poolId) return;
    setStarting(true);
    try {
      await call("cred_check_mfa_all", { pool_id: poolId });
      await onDone();
      onClose();
    } finally {
      setStarting(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={starting ? undefined : onClose}
      size="md"
      icon={<ShieldCheck className="h-8 w-8 text-primary" />}
      title={t("credentials.checkMfaAllTitle")}
      description={t("credentials.checkMfaAllDesc")}
      footer={
        <>
          <Button variant="outline" onClick={onClose} disabled={starting}>{t("credentials.cancel")}</Button>
          <Button onClick={start} disabled={starting || loading || !poolId || pools.length === 0}>
            {starting ? <Loader2 className="h-4 w-4 animate-spin" /> : <ShieldCheck className="h-4 w-4" />}
            {t("credentials.start")}
          </Button>
        </>
      }
    >
      <div className="mt-2 text-left">
        <label className="mb-1.5 block text-xs font-medium text-muted-foreground">{t("credentials.choosePool")}</label>
        {loading ? (
          <div className="flex items-center gap-2 text-sm text-muted-foreground"><Loader2 className="h-4 w-4 animate-spin" /> …</div>
        ) : pools.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("credentials.noPools")}</p>
        ) : (
          <select
            value={poolId}
            onChange={(e) => setPoolId(Number(e.target.value))}
            className="flex h-10 w-full rounded-md border border-input bg-background px-3 py-2 text-sm text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            {pools.map((p) => (
              <option key={p.ID} value={p.ID}>
                {p.Name} — {tf("credentials.poolSimultaneous", { n: p.Simultaneous })}
              </option>
            ))}
          </select>
        )}
      </div>
    </Modal>
  );
}

// statusMarkers returns the at-a-glance icon(s) for a credential's verification
// state: false positive, validated (+ MFA protected / MFA bypass), inconclusive,
// checking, failed, or not-yet-checked.
function statusMarkers(c, t, running) {
  if (c.FalsePositive) return [{ Icon: ShieldX, cls: "text-amber-500", title: t("credentials.falsePositive") }];
  if (running) return [{ Icon: Loader2, cls: "animate-spin text-muted-foreground", title: t("credentials.checking") }];
  const st = c.MFACheckStatus || "";
  if (st === "failed") return [{ Icon: ShieldAlert, cls: "text-muted-foreground", title: t("credentials.mfaFailed") }];
  if (st === "completed") {
    if (c.MFACredentialValid) {
      const out = [{ Icon: ShieldCheck, cls: "text-emerald-500", title: t("credentials.statusValidated") }];
      out.push(c.BypassMFA
        ? { Icon: ShieldOff, cls: "text-red-500", title: t("credentials.statusNoMfa") }
        : { Icon: Lock, cls: "text-sky-500", title: t("credentials.statusWithMfa") });
      return out;
    }
    return [{ Icon: HelpCircle, cls: "text-muted-foreground", title: t("credentials.statusInconclusive") }];
  }
  return [{ Icon: Minus, cls: "text-muted-foreground/40", title: t("credentials.mfaNever") }];
}

function CredRow({ c, expanded, onToggle, t, call, reload }) {
  const { show } = useSecrets();
  const [saving, setSaving] = useState(false);
  const [checking, setChecking] = useState(false);
  const fp = !!c.FalsePositive;
  const bypass = !!c.BypassMFA;
  const mfaStatus = c.MFACheckStatus || "";
  const mfaRunning = checking || mfaStatus === "pending" || mfaStatus === "running";
  const email = `${c.Username}${c.Domain ? `@${c.Domain}` : ""}`;

  const toggleFalsePositive = async (next) => {
    setSaving(true);
    try {
      await call("cred_set_false_positive", { id: c.ID, false_positive: next });
      await reload();
    } finally {
      setSaving(false);
    }
  };

  const runCheckMFA = async (e) => {
    e.stopPropagation();
    setChecking(true);
    try {
      await call("cred_check_mfa", { id: c.ID });
      await reload();
    } finally {
      setChecking(false);
    }
  };
  const details = [
    [t("credentials.user"), email],
    [t("credentials.password"), <Secret value={c.Password} />],
    [t("credentials.externalIp"), c.IP || "—"],
    ["Tor", c.IsTor ? <Badge status="running">Tor</Badge> : t("common.no")],
    [t("credentials.instance"), c.InstanceID || "—"],
    [t("credentials.campaign"), c.CampaignID ? `#${c.CampaignID}` : "—"],
    [t("common.date"), fmtDate(c.CreatedAt)],
  ];
  return (
    <>
      <tr className={`cursor-pointer border-b border-border/60 last:border-0 hover:bg-accent/40 ${fp ? "opacity-60" : ""}`} onClick={onToggle}>
        <td className="px-3 py-2 text-muted-foreground">{expanded ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}</td>
        <td className="px-3 py-2 font-medium">
          <span className="inline-flex flex-wrap items-center gap-2">
            <span className={fp ? "line-through decoration-amber-500/70" : ""}>{email}</span>
            {fp && <Badge status="cancelled" className="border-amber-500/40 bg-amber-500/10 text-amber-600 dark:text-amber-400"><ShieldAlert className="h-3 w-3" /> {t("credentials.falsePositive")}</Badge>}
            {bypass && <Badge status="failed" className="border-red-500/40 bg-red-500/10 text-red-600 dark:text-red-400"><ShieldAlert className="h-3 w-3" /> {t("credentials.bypassMfa")}</Badge>}
          </span>
        </td>
        <td className="px-3 py-2"><code className="rounded bg-muted px-1.5 py-0.5 text-xs"><Secret value={c.Password} /></code></td>
        <td className="px-3 py-2 font-mono text-xs">{c.IP || "—"}</td>
        <td className="px-3 py-2">{fmtDate(c.CreatedAt)}</td>
        <td className="px-3 py-2">
          <div className="flex items-center justify-center gap-1.5">
            {statusMarkers(c, t, mfaRunning).map(({ Icon, cls, title }, i) => (
              <Icon key={i} className={`h-4 w-4 ${cls}`} title={title} aria-label={title} />
            ))}
          </div>
        </td>
        <td className="px-3 py-2 text-right">
          <Button
            size="sm"
            variant="outline"
            disabled={mfaRunning}
            onClick={runCheckMFA}
            title={t("credentials.checkMfaHint")}
          >
            {mfaRunning ? <Loader2 className="h-4 w-4 animate-spin" /> : <ShieldCheck className="h-4 w-4" />}
            {mfaRunning ? t("credentials.checking") : t("credentials.checkMfa")}
          </Button>
        </td>
      </tr>
      {expanded && (
        <tr className="border-b border-border/60 bg-card/40">
          <td colSpan={7} className="px-4 py-4">
            <div className="grid gap-4 lg:grid-cols-[minmax(260px,340px)_1fr]">
              {/* Acquisition details */}
              <div>
                <div className="mb-2 inline-flex items-center gap-1.5 text-xs font-medium text-muted-foreground"><Info className="h-3.5 w-3.5" /> {t("credentials.detailsTitle")}</div>
                <table className="w-full overflow-hidden rounded-md border border-border text-sm">
                  <tbody>
                    {details.map(([k, v], i) => (
                      <tr key={i} className="border-b border-border/60 last:border-0">
                        <td className="w-32 bg-muted/30 px-3 py-1.5 align-top text-xs font-medium text-muted-foreground">{k}</td>
                        <td className="px-3 py-1.5 font-mono text-xs break-all">{v}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                {/* False-positive control */}
                <div
                  className="mt-3 flex items-start justify-between gap-3 rounded-md border border-border bg-muted/20 px-3 py-2.5"
                  onClick={(e) => e.stopPropagation()}
                >
                  <div className="space-y-0.5">
                    <p className="inline-flex items-center gap-1.5 text-xs font-medium"><ShieldAlert className="h-3.5 w-3.5 text-amber-500" /> {t("credentials.falsePositive")}</p>
                    <p className="text-xs text-muted-foreground">{t("credentials.falsePositiveHint")}</p>
                  </div>
                  <Switch
                    checked={fp}
                    disabled={saving}
                    onChange={toggleFalsePositive}
                    ariaLabel={t("credentials.falsePositive")}
                  />
                </div>
                {/* MFA gap-matrix check status */}
                <div className="mt-3 rounded-md border border-border bg-muted/20 px-3 py-2.5" onClick={(e) => e.stopPropagation()}>
                  <div className="mb-1.5 inline-flex items-center gap-1.5 text-xs font-medium">
                    <ShieldCheck className="h-3.5 w-3.5 text-primary" /> {t("credentials.mfaCheck")}
                  </div>
                  {bypass ? (
                    <Badge status="failed" className="border-red-500/40 bg-red-500/10 text-red-600 dark:text-red-400"><ShieldAlert className="h-3 w-3" /> {t("credentials.bypassMfa")}</Badge>
                  ) : mfaStatus === "completed" ? (
                    <Badge status="completed">{t("credentials.mfaNoBypass")}</Badge>
                  ) : mfaRunning ? (
                    <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground"><Loader2 className="h-3.5 w-3.5 animate-spin" /> {t("credentials.checking")}</span>
                  ) : mfaStatus === "failed" ? (
                    <Badge status="failed">{t("credentials.mfaFailed")}</Badge>
                  ) : (
                    <span className="text-xs text-muted-foreground">{t("credentials.mfaNever")}</span>
                  )}
                  {c.MFACheckInstanceID && (
                    <a
                      href={`/console/instance/${encodeURIComponent(c.MFACheckInstanceID)}`}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="ml-2 inline-block text-xs text-muted-foreground/60 transition-colors hover:text-primary hover:underline"
                      onClick={(e) => e.stopPropagation()}
                    >
                      {t("credentials.viewMfaLog")}
                    </a>
                  )}
                </div>
              </div>
              {/* Console log for this user */}
              <div className="min-w-0">
                <div className="mb-2 inline-flex items-center gap-1.5 text-xs font-medium text-muted-foreground"><Terminal className="h-3.5 w-3.5" /> {t("credentials.logTitle")}</div>
                {c.Log && c.Log.trim() ? (
                  <pre className="max-h-96 overflow-auto whitespace-pre-wrap break-all rounded-md border border-border bg-[#0b0e14] p-3 font-mono text-[12px] leading-relaxed">
                    {maskSecretsIn(c.Log, c.Password, show).split("\n").map((ln, i) => <div key={i}>{ansiToSpans(ln)}</div>)}
                  </pre>
                ) : (
                  <div className="rounded-md border border-border bg-[#0b0e14] p-3 text-xs text-muted-foreground">{t("credentials.noLog")}</div>
                )}
                {c.InstanceID && (
                  <a
                    href={`/console/instance/${encodeURIComponent(c.InstanceID)}`}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="mt-1.5 inline-block text-xs text-muted-foreground/60 transition-colors hover:text-primary hover:underline"
                    onClick={(e) => e.stopPropagation()}
                  >
                    {t("credentials.viewFullLog")}
                  </a>
                )}
              </div>
            </div>
          </td>
        </tr>
      )}
    </>
  );
}
