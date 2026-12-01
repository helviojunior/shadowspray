import { useState, useEffect, useRef, useCallback } from "react";
import { useNavigate } from "react-router-dom";
import { RefreshCw, RotateCcw, Clock, Loader2, CheckCircle2, XCircle, Ban, ListChecks, Terminal } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Badge, Spinner, StatCard, useAsync } from "components/common";
import { Button } from "components/ui/button";

// Status buckets shown as stat cards (inspired by the shadowindex Downloads
// screen): count + icon + colored left border per status, plus a total. Counts
// come from a real server-side aggregate (job_stats), NOT from the rows loaded
// in the (infinite-scroll) table. Clicking a card filters the list to that
// status; the Total card is the default view (non-finished jobs, running first).
const CARDS = [
  { key: "pending", labelKey: "jobs.statPending", color: "text-amber-400", border: "border-l-amber-400", ring: "ring-amber-400", icon: Clock },
  { key: "running", labelKey: "jobs.statRunning", color: "text-blue-400", border: "border-l-blue-400", ring: "ring-blue-400", icon: Loader2 },
  { key: "completed", labelKey: "jobs.statCompleted", color: "text-emerald-400", border: "border-l-emerald-400", ring: "ring-emerald-400", icon: CheckCircle2 },
  { key: "failed", labelKey: "jobs.statFailed", color: "text-red-400", border: "border-l-red-400", ring: "ring-red-400", icon: XCircle },
  { key: "cancelled", labelKey: "jobs.statCancelled", color: "text-muted-foreground", border: "border-l-border", ring: "ring-muted-foreground", icon: Ban },
  { key: "total", labelKey: "jobs.statTotal", color: "text-foreground", border: "border-l-primary", ring: "ring-primary", icon: ListChecks },
];

const PAGE = 50; // rows fetched per infinite-scroll page

export default function Jobs() {
  const { t, tf } = useI18n();
  const call = useCall();
  const navigate = useNavigate();
  const { data: campaigns } = useAsync(() => call("campaign_list"), []);
  const { data: stats, reload: reloadStats } = useAsync(() => call("job_stats", { campaign: 0 }), []);
  const [busy, setBusy] = useState(false);
  // null = default view (hide finished, running first). A status key filters to it.
  const [filter, setFilter] = useState(null);

  // Infinite-scroll table state. rows accumulate page by page; offset/hasMore
  // drive the next fetch. loadingRef guards against overlapping loads.
  const [rows, setRows] = useState([]);
  const [initial, setInitial] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [hasMore, setHasMore] = useState(true);
  const offsetRef = useRef(0);
  const loadingRef = useRef(false);
  const rowsRef = useRef([]);
  rowsRef.current = rows;

  const loadPage = useCallback(async (reset) => {
    if (loadingRef.current) return;
    loadingRef.current = true;
    if (reset) { setInitial(true); offsetRef.current = 0; setHasMore(true); }
    else setLoadingMore(true);
    try {
      const base = reset ? 0 : offsetRef.current;
      const res = (await call("job_list", {
        campaign: 0,
        limit: PAGE,
        offset: base,
        status: filter || "",
        hide_finished: !filter,
      })) || [];
      offsetRef.current = base + res.length;
      setRows((prev) => (reset ? res : [...prev, ...res]));
      setHasMore(res.length === PAGE);
    } finally {
      loadingRef.current = false;
      setInitial(false);
      setLoadingMore(false);
    }
  }, [call, filter]);

  // (Re)load the first page whenever the filter changes (loadPage identity
  // changes with it).
  useEffect(() => { loadPage(true); }, [loadPage]);

  // Auto-poll every 5s: refresh the stat cards and the currently-loaded rows
  // IN PLACE (re-fetch as many rows as are loaded, from the top) so the live
  // view updates without resetting scroll. Skips while a page load is in flight
  // or the tab is hidden.
  useEffect(() => {
    const id = setInterval(() => {
      if (document.hidden || loadingRef.current || initial) return;
      reloadStats();
      const count = Math.max(PAGE, rowsRef.current.length);
      loadingRef.current = true;
      call("job_list", { campaign: 0, limit: count, offset: 0, status: filter || "", hide_finished: !filter })
        .then((res) => {
          const arr = res || [];
          setRows(arr);
          offsetRef.current = arr.length;
          setHasMore(arr.length >= count);
        })
        .catch(() => {})
        .finally(() => { loadingRef.current = false; });
    }, 5000);
    return () => clearInterval(id);
  }, [call, filter, initial, reloadStats]);

  // Observe a sentinel below the table; fetch the next page as it approaches the
  // viewport. loadMoreRef is refreshed each render so the once-created observer
  // always calls the latest closure (current filter/hasMore).
  const sentinelRef = useRef(null);
  const loadMoreRef = useRef(null);
  loadMoreRef.current = () => {
    if (!initial && hasMore && !loadingRef.current) loadPage(false);
  };
  useEffect(() => {
    const el = sentinelRef.current;
    if (!el) return; // sentinel only mounts once the initial page has loaded
    const obs = new IntersectionObserver(
      (entries) => { if (entries[0].isIntersecting) loadMoreRef.current?.(); },
      { rootMargin: "400px" },
    );
    obs.observe(el);
    return () => obs.disconnect();
  }, [initial]);

  const campaignName = (id) => (campaigns || []).find((c) => c.ID === id)?.Name || `#${id}`;
  const statCount = (key) => {
    const s = stats || {};
    if (key === "total") return Object.values(s).reduce((a, b) => a + (b || 0), 0);
    return s[key] || 0;
  };
  const failedTotal = statCount("failed") + statCount("cancelled");

  const toggleFilter = (key) => setFilter((f) => (key === "total" ? null : f === key ? null : key));
  const refresh = () => { reloadStats(); loadPage(true); };
  const retry = async (id) => { await call("job_retry", { id }); refresh(); };
  const retryAllFailed = async () => {
    setBusy(true);
    try {
      const failed = (await call("job_list", { campaign: 0, status: "failed,cancelled" })) || [];
      for (const j of failed) await call("job_retry", { id: j.ID });
      refresh();
    } finally { setBusy(false); }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("jobs.title")}
        subtitle={t("jobs.subtitle")}
        actions={<Button size="sm" variant="outline" onClick={refresh}><RefreshCw className="h-4 w-4" /> {t("common.refresh")}</Button>}
      />

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
        {CARDS.map((c) => (
          <StatCard
            key={c.key}
            label={t(c.labelKey)}
            value={statCount(c.key)}
            color={c.color}
            border={c.border}
            ring={c.ring}
            icon={c.icon}
            active={c.key === "total" ? filter === null : filter === c.key}
            onClick={() => toggleFilter(c.key)}
          />
        ))}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <Button size="sm" variant="outline" onClick={retryAllFailed} loading={busy} disabled={!failedTotal}>
          <RotateCcw className="h-4 w-4" /> {t("jobs.retryFailed")}
        </Button>
        <div className="text-xs text-muted-foreground">
          {filter
            ? <button className="hover:underline" onClick={() => setFilter(null)}>{tf("jobs.filterView", { status: t(`jobs.stat${filter.charAt(0).toUpperCase()}${filter.slice(1)}`) })} · {t("jobs.clearFilter")}</button>
            : t("jobs.defaultView")}
        </div>
      </div>

      {initial ? <Spinner /> : (
        <>
          <Table
            rowKey={(j) => j.ID}
            onRowClick={(j) => navigate(`/jobs/${j.ID}`)}
            empty={filter ? t("jobs.empty") : t("jobs.emptyDefault")}
            columns={[
              { key: "idx", header: "#", render: (j) => j.Index + 1 },
              { key: "campaign", header: t("jobs.campaign"), render: (j) => campaignName(j.CampaignID) },
              { key: "file", header: t("jobs.file"), render: (j) => j.TargetFile },
              { key: "status", header: t("common.status"), render: (j) => <Badge status={j.Status} /> },
              { key: "attempt", header: t("jobs.attempt"), render: (j) => j.Attempt },
              { key: "ip", header: t("jobs.srcIp"), render: (j) => j.SrcIP || "—" },
              { key: "tor", header: "Tor", render: (j) => (j.IsTorIP ? t("common.yes") : "—") },
              { key: "instance", header: t("jobs.instance"), render: (j) => (j.InstanceID ? j.InstanceID.slice(0, 8) : "—") },
              {
                key: "act", header: "", render: (j) => (
                  <div className="flex gap-2" onClick={(e) => e.stopPropagation()}>
                    <button className="text-primary hover:underline" onClick={() => navigate(`/jobs/${j.ID}`)} title={t("jobs.console")}><Terminal className="h-4 w-4" /></button>
                    {(j.Status === "failed" || j.Status === "cancelled") && (
                      <button className="text-primary hover:underline" onClick={() => retry(j.ID)} title={t("jobs.retry")}><RotateCcw className="h-4 w-4" /></button>
                    )}
                  </div>
                ),
              },
            ]}
            rows={rows}
          />
          {/* Infinite-scroll sentinel + loading indicator. */}
          <div ref={sentinelRef} />
          {loadingMore && <div className="flex justify-center py-3"><Loader2 className="h-5 w-5 animate-spin text-muted-foreground" /></div>}
          {!hasMore && rows.length > 0 && (
            <div className="py-3 text-center text-xs text-muted-foreground">{tf("jobs.loadedCount", { n: rows.length })}</div>
          )}
        </>
      )}
    </div>
  );
}
