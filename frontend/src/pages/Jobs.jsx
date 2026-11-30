import { useState } from "react";
import { RefreshCw, RotateCcw } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function Jobs() {
  const { t } = useI18n();
  const call = useCall();
  const { data: campaigns } = useAsync(() => call("campaign_list"), []);
  const [campaign, setCampaign] = useState(0);
  const { data: jobs, loading, reload } = useAsync(
    () => (campaign ? call("job_list", { campaign: Number(campaign) }) : Promise.resolve([])),
    [campaign]
  );

  const retry = async (id) => { await call("job_retry", { id }); reload(); };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("jobs.title")}
        subtitle={t("jobs.subtitle")}
        actions={<Button size="sm" variant="outline" onClick={reload}><RefreshCw className="h-4 w-4" /> {t("common.refresh")}</Button>}
      />
      <select
        className="h-10 w-full max-w-md rounded-md border border-input bg-background px-3 text-sm"
        value={campaign}
        onChange={(e) => setCampaign(e.target.value)}
      >
        <option value={0}>{t("jobs.selectCampaign")}</option>
        {(campaigns || []).map((c) => <option key={c.GUID} value={c.ID}>{c.Name}</option>)}
      </select>

      {!campaign ? null : loading ? <Spinner /> : (
        <Table
          rowKey={(j) => j.ID}
          empty={t("jobs.empty")}
          columns={[
            { key: "idx", header: "#", render: (j) => j.Index + 1 },
            { key: "file", header: t("jobs.file"), render: (j) => j.TargetFile },
            { key: "status", header: t("common.status"), render: (j) => <Badge status={j.Status} /> },
            { key: "attempt", header: t("jobs.attempt"), render: (j) => j.Attempt },
            { key: "ip", header: t("jobs.srcIp"), render: (j) => j.SrcIP || "—" },
            { key: "tor", header: "Tor", render: (j) => (j.IsTorIP ? t("common.yes") : "—") },
            { key: "instance", header: t("jobs.instance"), render: (j) => (j.InstanceID ? j.InstanceID.slice(0, 8) : "—") },
            {
              key: "act", header: "", render: (j) =>
                (j.Status === "failed" || j.Status === "cancelled") ? (
                  <button className="text-primary hover:underline" onClick={() => retry(j.ID)} title={t("jobs.retry")}><RotateCcw className="h-4 w-4" /></button>
                ) : null,
            },
          ]}
          rows={jobs || []}
        />
      )}
    </div>
  );
}
