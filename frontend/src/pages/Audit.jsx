import { useState } from "react";
import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Spinner, useAsync } from "components/common";

// Outbound HTTP audit trail. Filterable by Docker instance id.
export default function Audit() {
  const call = useCall();
  const [instance, setInstance] = useState("");
  const { data: instances } = useAsync(() => call("audit_instances"), []);
  const { data, loading } = useAsync(() => call("audit_list", { instance, limit: 500 }), [instance]);

  return (
    <div className="space-y-6">
      <PageHeader title="Auditoria" subtitle="Trilha de requisições HTTP de saída (containers e webhooks)" />
      <select
        className="h-10 w-full max-w-md rounded-md border border-input bg-background px-3 text-sm"
        value={instance}
        onChange={(e) => setInstance(e.target.value)}
      >
        <option value="">Todas as instâncias</option>
        {(instances || []).map((i) => <option key={i} value={i}>{i.slice(0, 12)}</option>)}
      </select>
      {loading ? <Spinner /> : (
        <Table
          rowKey={(c) => c.ID}
          empty="Nenhuma chamada registrada."
          columns={[
            { key: "instance", header: "Instância", render: (c) => <span className="font-mono text-xs text-fuchsia-400">{(c.InstanceID || "—").slice(0, 10)}</span> },
            { key: "provider", header: "Provider", render: (c) => c.Provider || "—" },
            { key: "method", header: "Método", render: (c) => c.Method },
            { key: "url", header: "URL", render: (c) => <span className="block max-w-xs truncate font-mono text-xs">{c.URL}</span> },
            { key: "status", header: "Status", render: (c) => c.StatusCode || "—" },
            { key: "ms", header: "ms", render: (c) => c.DurationMS || "—" },
            { key: "date", header: "Data", render: (c) => fmtDate(c.CreatedAt) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
