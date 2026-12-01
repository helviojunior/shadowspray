import { Fragment, useMemo, useState } from "react";
import { RefreshCw, Search, ChevronRight, ChevronDown, AlertTriangle } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Switch } from "components/ui/switch";

const methodColor = (m) => ({
  GET: "text-blue-400", POST: "text-green-400", PUT: "text-amber-400",
  DELETE: "text-red-400", PATCH: "text-purple-400",
}[(m || "").toUpperCase()] || "text-muted-foreground");

const statusColor = (s, err) => {
  if (err || (s && s >= 500)) return "text-red-500";
  if (s && s >= 400) return "text-amber-500";
  if (s && s >= 200 && s < 300) return "text-green-500";
  return "text-muted-foreground";
};

// Json pretty-prints a JSON string/object into a mono block.
function Json({ data }) {
  if (data == null || data === "") return <span className="text-xs text-muted-foreground">—</span>;
  let txt;
  try { txt = typeof data === "string" ? (JSON.stringify(JSON.parse(data), null, 2)) : JSON.stringify(data, null, 2); }
  catch { txt = String(data); }
  return <pre className="max-h-64 overflow-auto whitespace-pre-wrap break-words rounded bg-muted/50 p-2 font-mono text-[11px]">{txt}</pre>;
}

// Outbound HTTP audit trail: colorized, with expandable request/response detail
// (mirrors the shadowindex External Calls screen).
export default function Audit() {
  const call = useCall();
  const { t } = useI18n();
  const [instance, setInstance] = useState("");
  const [q, setQ] = useState("");
  const [errorsOnly, setErrorsOnly] = useState(false);
  const [expanded, setExpanded] = useState({});
  const { data: instances } = useAsync(() => call("audit_instances"), []);
  const { data, loading, reload } = useAsync(() => call("audit_list", { instance, limit: 500 }), [instance]);

  const rows = useMemo(() => {
    const term = q.trim().toLowerCase();
    return (data || []).filter((c) => {
      if (errorsOnly && !c.Error && !(c.StatusCode >= 400)) return false;
      if (!term) return true;
      return [c.Provider, c.Context, c.URL, c.Method, c.InstanceID].some((x) => (x || "").toLowerCase().includes(term));
    });
  }, [data, q, errorsOnly]);

  const toggle = (id) => setExpanded((s) => ({ ...s, [id]: !s[id] }));

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("audit.title")}
        subtitle={t("audit.subtitle")}
        actions={<Button size="sm" variant="outline" onClick={reload}><RefreshCw className={loading ? "h-4 w-4 animate-spin" : "h-4 w-4"} /> {t("common.refresh")}</Button>}
      />

      <div className="flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/5 p-3 text-sm text-amber-600 dark:text-amber-400">
        <AlertTriangle className="h-4 w-4 flex-shrink-0" />{t("audit.notice")}
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <select
          className="h-10 rounded-md border border-input bg-background px-3 text-sm"
          value={instance}
          onChange={(e) => setInstance(e.target.value)}
        >
          <option value="">{t("audit.allInstances")}</option>
          {(instances || []).map((i) => <option key={i} value={i}>{i.slice(0, 12)}</option>)}
        </select>
        <div className="relative min-w-[240px] flex-1">
          <Search className="absolute left-2 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input className="pl-8" placeholder={t("audit.searchPlaceholder")} value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <label className="flex cursor-pointer items-center gap-2 text-sm">
          <Switch checked={errorsOnly} onChange={(v) => setErrorsOnly(v)} /> {t("audit.errorsOnly")}
        </label>
      </div>

      {loading ? <Spinner /> : (
        <div className="overflow-x-auto rounded-lg border border-border">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border bg-muted/40 text-left text-xs uppercase tracking-wide text-muted-foreground">
                <th className="w-6 px-3 py-2"></th>
                <th className="px-3 py-2 font-medium">{t("common.date")}</th>
                <th className="px-3 py-2 font-medium">{t("audit.instance")}</th>
                <th className="px-3 py-2 font-medium">{t("audit.provider")}</th>
                <th className="px-3 py-2 font-medium">{t("audit.context")}</th>
                <th className="px-3 py-2 font-medium">{t("audit.method")}</th>
                <th className="px-3 py-2 font-medium">URL</th>
                <th className="px-3 py-2 font-medium">{t("audit.remoteIp")}</th>
                <th className="px-3 py-2 text-right font-medium">{t("common.status")}</th>
                <th className="px-3 py-2 text-right font-medium">{t("audit.ms")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.length === 0 ? (
                <tr><td colSpan={10} className="py-8 text-center text-muted-foreground">{t("audit.empty")}</td></tr>
              ) : rows.map((c) => {
                const open = !!expanded[c.ID];
                return (
                  <Fragment key={c.ID}>
                    <tr className="cursor-pointer border-b border-border/60 hover:bg-accent/40" onClick={() => toggle(c.ID)}>
                      <td className="px-3 py-2">{open ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}</td>
                      <td className="whitespace-nowrap px-3 py-2 text-xs">{fmtDate(c.CreatedAt)}</td>
                      <td className="px-3 py-2 font-mono text-xs text-fuchsia-400">{(c.InstanceID || "—").slice(0, 10)}</td>
                      <td className="px-3 py-2 font-medium">{c.Provider || "—"}</td>
                      <td className="px-3 py-2 text-muted-foreground">{c.Context || "—"}</td>
                      <td className={`px-3 py-2 font-mono font-medium ${methodColor(c.Method)}`}>{c.Method}</td>
                      <td className="max-w-md truncate px-3 py-2 font-mono text-xs" title={c.URL}>{c.URL}</td>
                      <td className="px-3 py-2 font-mono text-xs text-muted-foreground">{c.RemoteIP || "—"}</td>
                      <td className={`px-3 py-2 text-right font-mono ${statusColor(c.StatusCode, c.Error)}`}>{c.Error ? t("audit.failed") : (c.StatusCode || "—")}</td>
                      <td className="px-3 py-2 text-right font-mono text-xs">{c.DurationMS != null ? c.DurationMS : "—"}</td>
                    </tr>
                    {open && (
                      <tr className="border-b border-border/60 bg-muted/20">
                        <td colSpan={10} className="px-3 py-3">
                          <div className="grid gap-4 p-1 md:grid-cols-2">
                            <div className="space-y-2">
                              <div className="text-xs font-semibold text-muted-foreground">{t("audit.reqHeaders")}</div>
                              <Json data={c.ReqHeaders} />
                              <div className="text-xs font-semibold text-muted-foreground">{t("audit.reqBody")}</div>
                              <Json data={c.ReqPayload} />
                            </div>
                            <div className="space-y-2">
                              <div className="text-xs font-semibold text-muted-foreground">{t("audit.respBody")}</div>
                              <Json data={c.RespPayload} />
                              {c.Error && (
                                <>
                                  <div className="text-xs font-semibold text-red-500">{t("audit.error")}</div>
                                  <pre className="whitespace-pre-wrap rounded bg-red-500/10 p-2 font-mono text-[11px] text-red-400">{c.Error}</pre>
                                </>
                              )}
                            </div>
                          </div>
                        </td>
                      </tr>
                    )}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
