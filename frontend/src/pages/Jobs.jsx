import { useState } from "react";
import { RefreshCw, RotateCcw } from "lucide-react";
import { useCall } from "lib/ss";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function Jobs() {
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
        title="Jobs"
        subtitle="Unidades de trabalho (arquivos de spray) por campanha"
        actions={<Button size="sm" variant="outline" onClick={reload}><RefreshCw className="h-4 w-4" /> Atualizar</Button>}
      />
      <select
        className="h-10 w-full max-w-md rounded-md border border-input bg-background px-3 text-sm"
        value={campaign}
        onChange={(e) => setCampaign(e.target.value)}
      >
        <option value={0}>Selecione uma campanha…</option>
        {(campaigns || []).map((c) => <option key={c.GUID} value={c.ID}>{c.Name}</option>)}
      </select>

      {!campaign ? null : loading ? <Spinner /> : (
        <Table
          rowKey={(j) => j.ID}
          empty="Nenhum job nesta campanha."
          columns={[
            { key: "idx", header: "#", render: (j) => j.Index + 1 },
            { key: "file", header: "Arquivo", render: (j) => j.TargetFile },
            { key: "status", header: "Status", render: (j) => <Badge status={j.Status} /> },
            { key: "attempt", header: "Tentativa", render: (j) => j.Attempt },
            { key: "ip", header: "IP origem", render: (j) => j.SrcIP || "—" },
            { key: "tor", header: "Tor", render: (j) => (j.IsTorIP ? "sim" : "—") },
            { key: "instance", header: "Instância", render: (j) => (j.InstanceID ? j.InstanceID.slice(0, 8) : "—") },
            {
              key: "act", header: "", render: (j) =>
                (j.Status === "failed" || j.Status === "cancelled") ? (
                  <button className="text-primary hover:underline" onClick={() => retry(j.ID)} title="Reenfileirar"><RotateCcw className="h-4 w-4" /></button>
                ) : null,
            },
          ]}
          rows={jobs || []}
        />
      )}
    </div>
  );
}
