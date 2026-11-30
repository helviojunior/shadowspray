import { Link, useNavigate } from "react-router-dom";
import { Plus, Activity } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function Hosts() {
  const call = useCall();
  const navigate = useNavigate();
  const { data, loading, reload } = useAsync(() => call("host_list"), []);

  const check = async (guid) => { await call("host_check", { guid }); setTimeout(reload, 1500); };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Docker"
        subtitle="Hosts Docker — abra um host para ver status e gerenciar imagens"
        actions={<Link to="/hosts/new"><Button size="sm"><Plus className="h-4 w-4" /> Adicionar host</Button></Link>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(h) => h.GUID}
          onRowClick={(h) => navigate(`/hosts/${h.GUID}`)}
          empty="Nenhum host configurado."
          columns={[
            { key: "name", header: "Nome", render: (h) => <span className="font-medium">{h.Name}</span> },
            { key: "kind", header: "Tipo", render: (h) => h.Kind },
            { key: "endpoint", header: "Endpoint", render: (h) => <code className="text-xs">{h.Endpoint || "(DOCKER_HOST/socket)"}</code> },
            { key: "status", header: "Status", render: (h) => <Badge status={h.Status} /> },
            { key: "image", header: "Imagem", render: (h) => (h.ImageReady ? "pronta" : "—") },
            { key: "ver", header: "Docker", render: (h) => h.Version || "—" },
            { key: "check", header: "Último check", render: (h) => fmtDate(h.LastCheck) },
            {
              key: "act", header: "", render: (h) => (
                <div onClick={(e) => e.stopPropagation()}>
                  <button className="text-blue-500 hover:underline" onClick={() => check(h.GUID)} title="Checar"><Activity className="h-4 w-4" /></button>
                </div>
              ),
            },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
