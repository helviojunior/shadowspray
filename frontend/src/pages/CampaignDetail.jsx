import { Link, useParams } from "react-router-dom";
import { PlayCircle, PauseCircle, StopCircle, Terminal } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useToast } from "contexts/ToastContext";
import { PageHeader, StatCard, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { useI18n } from "i18n";

export default function CampaignDetail() {
  const { guid } = useParams();
  const call = useCall();
  const { t, tf } = useI18n();
  const toast = useToast();
  const { data, loading, reload } = useAsync(() => call("campaign_get", { guid }), [guid]);
  const { data: jobs, reload: reloadJobs } = useAsync(() => (data ? call("job_list", { campaign: data.campaign.ID }) : Promise.resolve([])), [data]);

  if (loading || !data) return <Spinner />;
  const c = data.campaign;
  const stats = data.stats || {};

  const act = async (action) => {
    try {
      await call(action, { guid });
      if (action === "campaign_start") toast.success(t("campaignDetail.started"));
      setTimeout(() => { reload(); reloadJobs(); }, 500);
    } catch (e) {
      toast.error(e.message || t("campaignDetail.actionError"));
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={c.Name}
        subtitle={`${c.Mode} · ${c.Profile} · ${c.Domain || t("campaignDetail.noDomain")}`}
        actions={
          <div className="flex gap-2">
            <Link to={`/console?campaign=${c.ID}`}><Button size="sm" variant="outline"><Terminal className="h-4 w-4" /> {t("campaignDetail.console")}</Button></Link>
            <Button size="sm" onClick={() => act("campaign_start")}><PlayCircle className="h-4 w-4" /> {t("campaignDetail.start")}</Button>
            <Button size="sm" variant="outline" onClick={() => act("campaign_pause")}><PauseCircle className="h-4 w-4" /> {t("campaignDetail.pause")}</Button>
            <Button size="sm" variant="destructive" onClick={() => act("campaign_cancel")}><StopCircle className="h-4 w-4" /> {t("common.cancel")}</Button>
          </div>
        }
      />

      <div className="flex items-center gap-3">
        <Badge status={c.Status} />
        <span className="text-sm text-muted-foreground">{tf("campaignDetail.createdAt", { d: fmtDate(c.CreatedAt) })}</span>
      </div>

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-5">
        <StatCard label={t("campaignDetail.total")} value={c.TotalJobs} />
        <StatCard label={t("campaignDetail.pending")} value={stats.pending || 0} color="text-yellow-500" border="border-l-yellow-500" />
        <StatCard label={t("campaignDetail.running")} value={stats.running || 0} color="text-blue-500" border="border-l-blue-500" />
        <StatCard label={t("campaignDetail.completed")} value={stats.completed || 0} color="text-green-500" border="border-l-green-500" />
        <StatCard label={t("campaignDetail.failed")} value={stats.failed || 0} color="text-red-500" border="border-l-red-500" />
      </div>

      <div>
        <h2 className="mb-3 text-lg font-semibold">{t("campaignDetail.jobs")}</h2>
        <Table
          rowKey={(j) => j.ID}
          empty={t("campaignDetail.empty")}
          columns={[
            { key: "idx", header: "#", render: (j) => j.Index + 1 },
            { key: "file", header: t("campaignDetail.colFile"), render: (j) => j.TargetFile },
            { key: "status", header: t("common.status"), render: (j) => <Badge status={j.Status} /> },
            { key: "attempt", header: t("campaignDetail.colAttempt"), render: (j) => j.Attempt },
            { key: "ip", header: t("campaignDetail.colSrcIp"), render: (j) => j.SrcIP || "—" },
            { key: "instance", header: t("campaignDetail.colInstance"), render: (j) => j.InstanceID ? j.InstanceID.slice(0, 8) : "—" },
          ]}
          rows={jobs || []}
        />
      </div>
    </div>
  );
}
