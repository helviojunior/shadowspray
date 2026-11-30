import { Link } from "react-router-dom";
import { Rocket } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function Campaigns() {
  const call = useCall();
  const { data, loading } = useAsync(() => call("campaign_list"), []);

  return (
    <div className="space-y-6">
      <PageHeader
        title="Campanhas"
        subtitle="Campanhas de password spray, enumeração e recon"
        actions={<Link to="/campaigns/new"><Button size="sm"><Rocket className="h-4 w-4" /> Nova campanha</Button></Link>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(c) => c.GUID}
          empty="Nenhuma campanha."
          columns={[
            { key: "name", header: "Nome", render: (c) => <Link className="font-medium text-primary hover:underline" to={`/campaigns/${c.GUID}`}>{c.Name}</Link> },
            { key: "mode", header: "Modo", render: (c) => c.Mode },
            { key: "profile", header: "Perfil", render: (c) => c.Profile },
            { key: "domain", header: "Domínio", render: (c) => c.Domain || "—" },
            { key: "status", header: "Status", render: (c) => <Badge status={c.Status} /> },
            { key: "jobs", header: "Jobs", render: (c) => c.TotalJobs },
            { key: "created", header: "Criada", render: (c) => fmtDate(c.CreatedAt) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
