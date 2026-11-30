import { Link } from "react-router-dom";
import { Rocket } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { useI18n } from "i18n";

export default function Campaigns() {
  const call = useCall();
  const { t } = useI18n();
  const { data, loading } = useAsync(() => call("campaign_list"), []);

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("campaigns.title")}
        subtitle={t("campaigns.subtitle")}
        actions={<Link to="/campaigns/new"><Button size="sm"><Rocket className="h-4 w-4" /> {t("campaigns.new")}</Button></Link>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(c) => c.GUID}
          empty={t("campaigns.empty")}
          columns={[
            { key: "name", header: t("common.name"), render: (c) => <Link className="font-medium text-primary hover:underline" to={`/campaigns/${c.GUID}`}>{c.Name}</Link> },
            { key: "mode", header: t("campaigns.colMode"), render: (c) => c.Mode },
            { key: "profile", header: t("campaigns.colProfile"), render: (c) => c.Profile },
            { key: "domain", header: t("common.domain"), render: (c) => c.Domain || "—" },
            { key: "status", header: t("common.status"), render: (c) => <Badge status={c.Status} /> },
            { key: "jobs", header: t("campaigns.colJobs"), render: (c) => c.TotalJobs },
            { key: "created", header: t("campaigns.colCreated"), render: (c) => fmtDate(c.CreatedAt) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
