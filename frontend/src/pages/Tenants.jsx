import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Spinner, useAsync } from "components/common";

export default function Tenants() {
  const call = useCall();
  const { data, loading } = useAsync(() => call("tenant_list"), []);
  return (
    <div className="space-y-6">
      <PageHeader title="Tenant O365" subtitle="Resultado da enumeração de tenants Office 365" />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(t) => t.ID}
          empty="Nenhum tenant enumerado ainda."
          columns={[
            { key: "domain", header: "Domínio", render: (t) => <span className="font-medium">{t.Domain}</span> },
            { key: "name", header: "Tenant", render: (t) => t.TenantName || "—" },
            { key: "id", header: "Tenant ID", render: (t) => t.TenantID || "—" },
            { key: "ns", header: "Namespace", render: (t) => t.NamespaceType || "—" },
            { key: "date", header: "Coletado", render: (t) => fmtDate(t.CreatedAt) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
