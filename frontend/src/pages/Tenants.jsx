import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Spinner, useAsync } from "components/common";

export default function Tenants() {
  const { t } = useI18n();
  const call = useCall();
  const { data, loading } = useAsync(() => call("tenant_list"), []);
  return (
    <div className="space-y-6">
      <PageHeader title={t("tenants.title")} subtitle={t("tenants.subtitle")} />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(row) => row.ID}
          empty={t("tenants.empty")}
          columns={[
            { key: "domain", header: t("common.domain"), render: (row) => <span className="font-medium">{row.Domain}</span> },
            { key: "name", header: t("tenants.tenant"), render: (row) => row.TenantName || "—" },
            { key: "id", header: t("tenants.tenantId"), render: (row) => row.TenantID || "—" },
            { key: "ns", header: t("tenants.namespace"), render: (row) => row.NamespaceType || "—" },
            { key: "date", header: t("tenants.collected"), render: (row) => fmtDate(row.CreatedAt) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
