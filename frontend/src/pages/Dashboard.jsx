import { Link } from "react-router-dom";
import { Rocket, PlayCircle, KeyRound, Server } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { PageHeader, StatCard, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function Dashboard() {
  const call = useCall();
  const { data: campaigns, loading } = useAsync(() => call("campaign_list"), []);
  const { data: creds } = useAsync(() => call("cred_list", { campaign: 0 }), []);
  const { data: hosts } = useAsync(() => call("host_list"), []);

  const list = campaigns || [];
  const running = list.filter((c) => c.Status === "running").length;
  const healthyHosts = (hosts || []).filter((h) => h.Status === "healthy").length;

  return (
    <div className="space-y-6">
      <PageHeader
        title="Dashboard"
        subtitle="Visão geral do orquestrador de password spray"
        actions={
          <Link to="/campaigns/new">
            <Button size="sm"><Rocket className="h-4 w-4" /> Nova campanha</Button>
          </Link>
        }
      />

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <StatCard label="Campanhas" value={list.length} color="text-blue-500" border="border-l-blue-500" icon={Rocket} />
        <StatCard label="Em execução" value={running} color="text-green-500" border="border-l-green-500" icon={PlayCircle} />
        <StatCard label="Credenciais" value={(creds || []).length} color="text-emerald-500" border="border-l-emerald-500" icon={KeyRound} />
        <StatCard label="Hosts ativos" value={healthyHosts} color="text-cyan-500" border="border-l-cyan-500" icon={Server} />
      </div>

      <div>
        <h2 className="mb-3 text-lg font-semibold">Campanhas recentes</h2>
        {loading ? <Spinner /> : (
          <Table
            rowKey={(c) => c.GUID}
            empty="Nenhuma campanha ainda. Crie a primeira."
            columns={[
              { key: "name", header: "Nome", render: (c) => <Link className="font-medium text-primary hover:underline" to={`/campaigns/${c.GUID}`}>{c.Name}</Link> },
              { key: "mode", header: "Modo", render: (c) => c.Mode },
              { key: "domain", header: "Domínio", render: (c) => c.Domain || "—" },
              { key: "status", header: "Status", render: (c) => <Badge status={c.Status} /> },
              { key: "jobs", header: "Jobs", render: (c) => c.TotalJobs },
              { key: "created", header: "Criada", render: (c) => fmtDate(c.CreatedAt) },
            ]}
            rows={list.slice(0, 10)}
          />
        )}
      </div>
    </div>
  );
}
