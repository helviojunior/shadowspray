import { Link, useNavigate } from "react-router-dom";
import { Plus, Trash2, Pencil } from "lucide-react";
import { useCall } from "lib/ss";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function Pools() {
  const call = useCall();
  const navigate = useNavigate();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("pool_list"), []);

  const del = async (p) => {
    if (await confirm({ title: `Remover o pool “${p.Name}”?`, variant: "danger" })) {
      await call("pool_delete", { guid: p.GUID });
      reload();
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Spray Pools"
        subtitle="Política de execução: concorrência, delays, Tor/proxy"
        actions={<Link to="/pools/new"><Button size="sm"><Plus className="h-4 w-4" /> Novo pool</Button></Link>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(p) => p.GUID}
          onRowClick={(p) => navigate(`/pools/${p.GUID}/edit`)}
          empty="Nenhum pool."
          columns={[
            { key: "name", header: "Nome", render: (p) => <span className="font-medium">{p.Name}</span> },
            { key: "sim", header: "Simultâneos", render: (p) => p.Simultaneous },
            { key: "delay", header: "Delay (ms)", render: (p) => `${p.DelayMinMS}–${p.DelayMaxMS}` },
            { key: "tor", header: "Tor", render: (p) => (p.UseTor ? "sim" : "não") },
            { key: "proxy", header: "Proxy", render: (p) => p.Proxy || "—" },
            { key: "act", header: "", render: (p) => (
              <div className="flex gap-2" onClick={(e) => e.stopPropagation()}>
                <Link className="text-foreground/70 hover:text-foreground" to={`/pools/${p.GUID}/edit`} title="Editar"><Pencil className="h-4 w-4" /></Link>
                <button className="text-red-500 hover:underline" onClick={() => del(p)} title="Remover"><Trash2 className="h-4 w-4" /></button>
              </div>
            ) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
