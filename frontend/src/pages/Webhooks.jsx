import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Plus, Trash2, Send, Pencil } from "lucide-react";
import { useCall } from "lib/ss";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Spinner, Badge, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Modal } from "components/ui/modal";

export default function Webhooks() {
  const call = useCall();
  const navigate = useNavigate();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("webhook_list"), []);
  const [testResult, setTestResult] = useState(null);

  const del = async (w) => {
    if (await confirm({ title: `Remover o webhook “${w.Name}”?`, variant: "danger" })) {
      await call("webhook_delete", { guid: w.GUID });
      reload();
    }
  };
  const test = async (guid) => { setTestResult(await call("webhook_test", { guid })); };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Webhooks"
        subtitle="Alerta sistemas externos quando uma credencial é encontrada ou a campanha conclui"
        actions={<Link to="/webhooks/new"><Button size="sm"><Plus className="h-4 w-4" /> Novo webhook</Button></Link>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(w) => w.GUID}
          onRowClick={(w) => navigate(`/webhooks/${w.GUID}/edit`)}
          empty="Nenhum webhook."
          columns={[
            { key: "name", header: "Nome", render: (w) => <span className="font-medium">{w.Name}</span> },
            { key: "event", header: "Evento", render: (w) => w.Event },
            { key: "enabled", header: "", render: (w) => <Badge status={w.Enabled ? "healthy" : "unknown"}>{w.Enabled ? "ativo" : "inativo"}</Badge> },
            { key: "url", header: "URL", render: (w) => <span className="block max-w-xs truncate font-mono text-xs">{w.URL}</span> },
            { key: "ct", header: "Tipo", render: (w) => w.ContentType },
            { key: "rcpt", header: "Destinatários", render: (w) => (w.Recipients || []).length || "—" },
            {
              key: "act", header: "", render: (w) => (
                <div className="flex gap-2" onClick={(e) => e.stopPropagation()}>
                  <button className="text-primary hover:underline" onClick={() => test(w.GUID)} title="Testar"><Send className="h-4 w-4" /></button>
                  <Link className="text-foreground/70 hover:text-foreground" to={`/webhooks/${w.GUID}/edit`} title="Editar"><Pencil className="h-4 w-4" /></Link>
                  <button className="text-red-500 hover:underline" onClick={() => del(w)} title="Remover"><Trash2 className="h-4 w-4" /></button>
                </div>
              ),
            },
          ]}
          rows={data || []}
        />
      )}

      <Modal open={!!testResult} onClose={() => setTestResult(null)} title="Resultado do teste" size="lg">
        <pre className="max-h-80 overflow-auto rounded-md bg-muted p-3 text-left font-mono text-xs">{JSON.stringify(testResult, null, 2)}</pre>
      </Modal>
    </div>
  );
}
