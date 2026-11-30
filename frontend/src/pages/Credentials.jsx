import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Spinner, useAsync } from "components/common";

export default function Credentials() {
  const call = useCall();
  const { data, loading } = useAsync(() => call("cred_list", { campaign: 0 }), []);
  return (
    <div className="space-y-6">
      <PageHeader title="Credenciais" subtitle="Credenciais válidas encontradas" />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(c) => c.ID}
          empty="Nenhuma credencial encontrada ainda."
          columns={[
            { key: "user", header: "Usuário", render: (c) => <span className="font-medium">{c.Username}{c.Domain ? `@${c.Domain}` : ""}</span> },
            { key: "pass", header: "Senha", render: (c) => <code className="rounded bg-muted px-1.5 py-0.5 text-xs">{c.Password}</code> },
            { key: "ip", header: "IP", render: (c) => c.IP || "—" },
            { key: "date", header: "Data", render: (c) => fmtDate(c.CreatedAt) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
