import { Download } from "lucide-react";
import { useCall, downloadBase64, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

// Source-IP utilization: first/last activity per egress IP (o365spray report).
export default function Utilization() {
  const { t } = useI18n();
  const call = useCall();
  const { data, loading } = useAsync(() => call("utilization", { campaign: 0 }), []);

  const exportXlsx = async () => {
    const r = await call("export_utilization", { campaign: 0, format: "xlsx" });
    downloadBase64(r.data, r.filename, r.content_type);
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("utilization.title")}
        subtitle={t("utilization.subtitle")}
        actions={<Button size="sm" variant="outline" onClick={exportXlsx} disabled={!data || !data.length}><Download className="h-4 w-4" /> XLSX</Button>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(u) => u.SrcIP}
          empty={t("utilization.empty")}
          columns={[
            { key: "ip", header: t("utilization.srcIp"), render: (u) => <span className="font-mono">{u.SrcIP}</span> },
            { key: "first", header: t("utilization.firstUse"), render: (u) => fmtDate(u.First) },
            { key: "last", header: t("utilization.lastUse"), render: (u) => fmtDate(u.Last) },
            { key: "tor", header: t("utilization.isTor"), render: (u) => (u.IsTor ? <Badge status="running">Tor</Badge> : <span className="text-muted-foreground">{t("common.no")}</span>) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
