import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Spinner, useAsync } from "components/common";

// Source-IP utilization: first/last activity per egress IP (o365spray report).
export default function Utilization() {
  const { t } = useI18n();
  const call = useCall();
  const { data, loading } = useAsync(() => call("utilization", { campaign: 0 }), []);
  return (
    <div className="space-y-6">
      <PageHeader title={t("utilization.title")} subtitle={t("utilization.subtitle")} />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(u) => u.SrcIP}
          empty={t("utilization.empty")}
          columns={[
            { key: "ip", header: t("utilization.srcIp"), render: (u) => <span className="font-mono">{u.SrcIP}</span> },
            { key: "first", header: t("utilization.firstUse"), render: (u) => fmtDate(u.First) },
            { key: "last", header: t("utilization.lastUse"), render: (u) => fmtDate(u.Last) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
