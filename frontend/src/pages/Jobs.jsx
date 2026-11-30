import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { RefreshCw, RotateCcw, Clock, Loader2, CheckCircle2, XCircle, Ban, ListChecks, Terminal } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Badge, Spinner, StatCard, useAsync } from "components/common";
import { Button } from "components/ui/button";

// Status buckets shown as stat cards (inspired by the shadowindex Downloads
// screen): count + icon + colored left border per status, plus a total.
const CARDS = [
  { key: "pending", labelKey: "jobs.statPending", color: "text-amber-400", border: "border-l-amber-400", icon: Clock },
  { key: "running", labelKey: "jobs.statRunning", color: "text-blue-400", border: "border-l-blue-400", icon: Loader2 },
  { key: "completed", labelKey: "jobs.statCompleted", color: "text-emerald-400", border: "border-l-emerald-400", icon: CheckCircle2 },
  { key: "failed", labelKey: "jobs.statFailed", color: "text-red-400", border: "border-l-red-400", icon: XCircle },
  { key: "cancelled", labelKey: "jobs.statCancelled", color: "text-muted-foreground", border: "border-l-border", icon: Ban },
  { key: "total", labelKey: "jobs.statTotal", color: "text-foreground", border: "border-l-primary", icon: ListChecks },
];

export default function Jobs() {
  const { t } = useI18n();
  const call = useCall();
  const navigate = useNavigate();
  const { data: campaigns } = useAsync(() => call("campaign_list"), []);
  const [busy, setBusy] = useState(false);
  const { data: jobs, loading, reload } = useAsync(() => call("job_list", { campaign: 0 }), []);

  const campaignName = (id) => (campaigns || []).find((c) => c.ID === id)?.Name || `#${id}`;
  const list = jobs || [];
  const count = (s) => (s === "total" ? list.length : list.filter((j) => j.Status === s).length);
  const failed = list.filter((j) => j.Status === "failed" || j.Status === "cancelled");

  const retry = async (id) => { await call("job_retry", { id }); reload(); };
  const retryAllFailed = async () => {
    setBusy(true);
    try { for (const j of failed) await call("job_retry", { id: j.ID }); reload(); }
    finally { setBusy(false); }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("jobs.title")}
        subtitle={t("jobs.subtitle")}
        actions={<Button size="sm" variant="outline" onClick={reload}><RefreshCw className="h-4 w-4" /> {t("common.refresh")}</Button>}
      />
      {loading ? <Spinner /> : (
        <>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
            {CARDS.map((c) => (
              <StatCard key={c.key} label={t(c.labelKey)} value={count(c.key)} color={c.color} border={c.border} icon={c.icon} />
            ))}
          </div>

          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="outline" onClick={retryAllFailed} loading={busy} disabled={!failed.length}>
              <RotateCcw className="h-4 w-4" /> {t("jobs.retryFailed")}
            </Button>
          </div>

          <Table
            rowKey={(j) => j.ID}
            onRowClick={(j) => navigate(`/jobs/${j.ID}`)}
            empty={t("jobs.empty")}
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
            rows={list}
          />
        </>
      )}
    </div>
  );
}
