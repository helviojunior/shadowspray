import { Link, useNavigate } from "react-router-dom";
import { Plus, Trash2, Building2 } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function Clients() {
  const call = useCall();
  const navigate = useNavigate();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("client_list"), []);

  const del = async (c) => {
    if (await confirm({ title: `Remover o cliente “${c.Name}”?`, variant: "danger" })) {
      await call("client_delete", { guid: c.GUID });
      reload();
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Clientes"
        subtitle="Cadastro de clientes e seus domínios"
        actions={<Link to="/clients/new"><Button size="sm"><Plus className="h-4 w-4" /> Novo cliente</Button></Link>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(c) => c.GUID}
          onRowClick={(c) => navigate(`/clients/${c.GUID}`)}
          empty="Nenhum cliente. Cadastre o primeiro."
          columns={[
            { key: "name", header: "Nome", render: (c) => <span className="inline-flex items-center gap-2 font-medium"><Building2 className="h-4 w-4 text-muted-foreground" />{c.Name}</span> },
            { key: "domains", header: "Domínios", render: (c) => (c.Domains || []).join(", ") || "—" },
            { key: "count", header: "#", render: (c) => (c.Domains || []).length },
            { key: "created", header: "Criado", render: (c) => fmtDate(c.CreatedAt) },
            { key: "act", header: "", render: (c) => (
              <div onClick={(e) => e.stopPropagation()}>
                <button className="text-red-500 hover:underline" onClick={() => del(c)} title="Remover"><Trash2 className="h-4 w-4" /></button>
              </div>
            ) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
