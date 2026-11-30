import { Link } from "react-router-dom";
import { Plus, Trash2, FileText } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Spinner, Badge, useAsync } from "components/common";
import { Button } from "components/ui/button";

function human(n) {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

export default function Wordlists() {
  const call = useCall();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("wordlist_list"), []);

  const del = async (w) => {
    if (await confirm({ title: `Remover a wordlist “${w.Name}”?`, variant: "danger" })) {
      await call("wordlist_delete", { guid: w.GUID });
      reload();
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Wordlists"
        subtitle="Listas de usuários/senhas — upload de arquivo ou download por URL"
        actions={<Link to="/resources/wordlists/new"><Button size="sm"><Plus className="h-4 w-4" /> Nova wordlist</Button></Link>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(w) => w.GUID}
          empty="Nenhuma wordlist. Faça upload ou importe por URL."
          columns={[
            { key: "name", header: "Nome", render: (w) => <span className="inline-flex items-center gap-2 font-medium"><FileText className="h-4 w-4 text-muted-foreground" />{w.Name}</span> },
            { key: "source", header: "Origem", render: (w) => <Badge status={w.Source === "url" ? "running" : "completed"}>{w.Source}</Badge> },
            { key: "lines", header: "Linhas", render: (w) => w.Lines.toLocaleString() },
            { key: "size", header: "Tamanho", render: (w) => human(w.Size) },
            { key: "url", header: "URL", render: (w) => w.URL ? <span className="block max-w-xs truncate font-mono text-xs">{w.URL}</span> : "—" },
            { key: "date", header: "Criada", render: (w) => fmtDate(w.CreatedAt) },
            { key: "act", header: "", render: (w) => <button className="text-red-500 hover:underline" onClick={() => del(w)}><Trash2 className="h-4 w-4" /></button> },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
