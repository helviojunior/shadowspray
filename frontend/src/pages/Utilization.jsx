import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Spinner, useAsync } from "components/common";

// Source-IP utilization: first/last activity per egress IP (o365spray report).
export default function Utilization() {
  const call = useCall();
  const { data, loading } = useAsync(() => call("utilization", { campaign: 0 }), []);
  return (
    <div className="space-y-6">
      <PageHeader title="Utilização" subtitle="Janela de uso por IP de origem (egress)" />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(u) => u.SrcIP}
          empty="Sem dados de utilização ainda."
          columns={[
            { key: "ip", header: "IP de origem", render: (u) => <span className="font-mono">{u.SrcIP}</span> },
            { key: "first", header: "Primeiro uso", render: (u) => fmtDate(u.First) },
            { key: "last", header: "Último uso", render: (u) => fmtDate(u.Last) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
