import { Link, useParams } from "react-router-dom";
import { PlayCircle, PauseCircle, StopCircle, Terminal } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useToast } from "contexts/ToastContext";
import { PageHeader, StatCard, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function CampaignDetail() {
  const { guid } = useParams();
  const call = useCall();
  const { data, loading, reload } = useAsync(() => call("campaign_get", { guid }), [guid]);
  const { data: jobs, reload: reloadJobs } = useAsync(() => (data ? call("job_list", { campaign: data.campaign.ID }) : Promise.resolve([])), [data]);

  if (loading || !data) return <Spinner />;
  const c = data.campaign;
  const stats = data.stats || {};

  const toast = useToast();
  const act = async (action) => {
    try {
      await call(action, { guid });
      if (action === "campaign_start") toast.success("Campanha iniciada");
      setTimeout(() => { reload(); reloadJobs(); }, 500);
    } catch (e) {
      toast.error(e.message || "Falha na ação");
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={c.Name}
        subtitle={`${c.Mode} · ${c.Profile} · ${c.Domain || "sem domínio"}`}
        actions={
          <div className="flex gap-2">
            <Link to={`/console?campaign=${c.ID}`}><Button size="sm" variant="outline"><Terminal className="h-4 w-4" /> Console</Button></Link>
            <Button size="sm" onClick={() => act("campaign_start")}><PlayCircle className="h-4 w-4" /> Iniciar</Button>
            <Button size="sm" variant="outline" onClick={() => act("campaign_pause")}><PauseCircle className="h-4 w-4" /> Pausar</Button>
            <Button size="sm" variant="destructive" onClick={() => act("campaign_cancel")}><StopCircle className="h-4 w-4" /> Cancelar</Button>
          </div>
        }
      />

      <div className="flex items-center gap-3">
        <Badge status={c.Status} />
        <span className="text-sm text-muted-foreground">Criada {fmtDate(c.CreatedAt)}</span>
      </div>

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-5">
        <StatCard label="Total" value={c.TotalJobs} />
        <StatCard label="Pendentes" value={stats.pending || 0} color="text-yellow-500" border="border-l-yellow-500" />
        <StatCard label="Rodando" value={stats.running || 0} color="text-blue-500" border="border-l-blue-500" />
        <StatCard label="Concluídos" value={stats.completed || 0} color="text-green-500" border="border-l-green-500" />
        <StatCard label="Falhos" value={stats.failed || 0} color="text-red-500" border="border-l-red-500" />
      </div>

      <div>
        <h2 className="mb-3 text-lg font-semibold">Jobs</h2>
        <Table
          rowKey={(j) => j.ID}
          empty="Nenhum job."
          columns={[
            { key: "idx", header: "#", render: (j) => j.Index + 1 },
            { key: "file", header: "Arquivo", render: (j) => j.TargetFile },
            { key: "status", header: "Status", render: (j) => <Badge status={j.Status} /> },
            { key: "attempt", header: "Tentativa", render: (j) => j.Attempt },
            { key: "ip", header: "IP origem", render: (j) => j.SrcIP || "—" },
            { key: "instance", header: "Instância", render: (j) => j.InstanceID ? j.InstanceID.slice(0, 8) : "—" },
          ]}
          rows={jobs || []}
        />
      </div>
    </div>
  );
}
