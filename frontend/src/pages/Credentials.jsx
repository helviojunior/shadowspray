import { Download } from "lucide-react";
import { useCall, fmtDate, downloadBase64 } from "lib/ss";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function Credentials() {
  const call = useCall();
  const { data, loading } = useAsync(() => call("cred_list", { campaign: 0 }), []);
  const exportXlsx = async () => {
    const r = await call("export_valid", { campaign: 0 });
    downloadBase64(r.data, r.filename, r.content_type);
  };
  return (
    <div className="space-y-6">
      <PageHeader
        title="Credenciais"
        subtitle="Credenciais válidas encontradas"
        actions={<Button size="sm" variant="outline" onClick={exportXlsx}><Download className="h-4 w-4" /> Exportar XLSX</Button>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(c) => c.ID}
          empty="Nenhuma credencial encontrada ainda."
          columns={[
            { key: "user", header: "Usuário", render: (c) => <span className="font-medium">{c.Username}{c.Domain ? `@${c.Domain}` : ""}</span> },
            { key: "pass", header: "Senha", render: (c) => <code className="rounded bg-muted px-1.5 py-0.5 text-xs">{c.Password}</code> },
            { key: "ip", header: "IP", render: (c) => c.IP || "—" },
            { key: "date", header: "Data", render: (c) => fmtDate(c.CreatedAt) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
