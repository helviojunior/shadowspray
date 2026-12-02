import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { PlayCircle, PauseCircle, StopCircle, Terminal, Trash2 } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useToast } from "contexts/ToastContext";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, StatCard, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { useI18n } from "i18n";

export default function CampaignDetail() {
  const { guid } = useParams();
  const call = useCall();
  const navigate = useNavigate();
  const { t, tf } = useI18n();
  const toast = useToast();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("campaign_get", { guid }), [guid]);
  const { data: jobs, reload: reloadJobs } = useAsync(() => (data ? call("job_list", { campaign: data.campaign.ID }) : Promise.resolve([])), [data]);
  // Selectable stat filter: null = no card selected (hide completed jobs);
  // otherwise show only jobs matching the selected status. Clicking a card
  // again clears the selection. Card counts always reflect real stats.
  const [statusFilter, setStatusFilter] = useState(null);
  const toggleFilter = (status) => setStatusFilter((prev) => (prev === status ? null : status));

  if (loading || !data) return <Spinner />;
  const c = data.campaign;
  const stats = data.stats || {};
  // Status-driven controls: a finalized (completed/cancelled) campaign offers no
  // run controls; running offers pause/cancel; draft/paused offers start.
  const running = c.Status === "running";
  const finalized = c.Status === "completed" || c.Status === "cancelled";
  const canStart = !running && !finalized;

  const act = async (action) => {
    try {
      await call(action, { guid });
      if (action === "campaign_start") toast.success(t("campaignDetail.started"));
      setTimeout(() => { reload(); reloadJobs(); }, 500);
    } catch (e) {
      toast.error(e.message || t("campaignDetail.actionError"));
    }
  };
  const del = async () => {
    if (!(await confirm({ title: tf("campaignDetail.confirmDelete", { name: c.Name }), variant: "danger" }))) return;
    try {
      await call("campaign_delete", { guid });
      toast.success(t("campaignDetail.deleted"));
      navigate("/campaigns");
    } catch (e) {
      toast.error(e.message || t("campaignDetail.actionError"));
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={c.Name}
        subtitle={`${t(`campaigns.mode${{ spray: "Spray", credential: "Credential", "user-enum": "UserEnum", "tenant-recon": "Recon" }[c.Mode] || ""}`, c.Mode)} · ${t(`campaigns.profile${{ full: "Full", "python-direto": "Direct" }[c.Profile] || ""}`, c.Profile)} · ${c.Domain === "*" ? t("common.allDomains") : c.Domain || t("campaignDetail.noDomain")}`}
        actions={
          <div className="flex gap-2">
            <Link to={`/console?campaign=${c.ID}`}><Button size="sm" variant="outline"><Terminal className="h-4 w-4" /> {t("campaignDetail.console")}</Button></Link>
            {canStart && <Button size="sm" onClick={() => act("campaign_start")}><PlayCircle className="h-4 w-4" /> {t("campaignDetail.start")}</Button>}
            {running && <Button size="sm" variant="outline" onClick={() => act("campaign_pause")}><PauseCircle className="h-4 w-4" /> {t("campaignDetail.pause")}</Button>}
            {(running || c.Status === "paused") && <Button size="sm" variant="destructive" onClick={() => act("campaign_cancel")}><StopCircle className="h-4 w-4" /> {t("common.cancel")}</Button>}
            {!running && <Button size="sm" variant="destructive" onClick={del}><Trash2 className="h-4 w-4" /> {t("common.delete")}</Button>}
          </div>
        }
      />

      <div className="flex items-center gap-3">
        <Badge status={c.Status} />
        <span className="text-sm text-muted-foreground">{tf("campaignDetail.createdAt", { d: fmtDate(c.CreatedAt) })}</span>
      </div>

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-5">
        <StatCard label={t("campaignDetail.total")} value={c.TotalJobs} />
        <StatCard label={t("campaignDetail.pending")} value={stats.pending || 0} color="text-yellow-500" border="border-l-yellow-500" ring="ring-yellow-500" active={statusFilter === "pending"} onClick={() => toggleFilter("pending")} />
        <StatCard label={t("campaignDetail.running")} value={stats.running || 0} color="text-blue-500" border="border-l-blue-500" ring="ring-blue-500" active={statusFilter === "running"} onClick={() => toggleFilter("running")} />
        <StatCard label={t("campaignDetail.completed")} value={stats.completed || 0} color="text-green-500" border="border-l-green-500" ring="ring-green-500" active={statusFilter === "completed"} onClick={() => toggleFilter("completed")} />
        <StatCard label={t("campaignDetail.failed")} value={stats.failed || 0} color="text-red-500" border="border-l-red-500" ring="ring-red-500" active={statusFilter === "failed"} onClick={() => toggleFilter("failed")} />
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
            { key: "act", header: "", render: (j) => <button className="text-primary hover:underline" onClick={(e) => { e.stopPropagation(); navigate(`/jobs/${j.ID}`); }} title={t("jobs.console")}><Terminal className="h-4 w-4" /></button> },
          ]}
          onRowClick={(j) => navigate(`/jobs/${j.ID}`)}
          rows={(() => {
            const all = jobs || [];
            if (statusFilter) return all.filter((j) => j.Status === statusFilter);
            // No card selected: hide completed jobs only while some are still
            // pending; once nothing is pending, show everything (completed included).
            const hasPending = all.some((j) => j.Status === "pending");
            return hasPending ? all.filter((j) => j.Status !== "completed") : all;
          })()}
        />
      </div>
    </div>
  );
}
