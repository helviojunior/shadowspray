import { Download } from "lucide-react";
import { useCall, fmtDate, downloadBase64 } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

export default function Credentials() {
  const { t } = useI18n();
  const call = useCall();
  const { data, loading } = useAsync(() => call("cred_list", { campaign: 0 }), []);
  const exportAs = async (format) => {
    const r = await call("export_valid", { campaign: 0, format });
    downloadBase64(r.data, r.filename, r.content_type);
  };
  return (
    <div className="space-y-6">
      <PageHeader
        title={t("credentials.title")}
        subtitle={t("credentials.subtitle")}
        actions={
          <div className="flex gap-2">
            <Button size="sm" variant="outline" onClick={() => exportAs("xlsx")}><Download className="h-4 w-4" /> XLSX</Button>
            <Button size="sm" variant="outline" onClick={() => exportAs("csv")}><Download className="h-4 w-4" /> CSV</Button>
          </div>
        }
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(c) => c.ID}
          empty={t("credentials.empty")}
          columns={[
            { key: "user", header: t("credentials.user"), render: (c) => <span className="font-medium">{c.Username}{c.Domain ? `@${c.Domain}` : ""}</span> },
            { key: "pass", header: t("credentials.password"), render: (c) => <code className="rounded bg-muted px-1.5 py-0.5 text-xs">{c.Password}</code> },
            { key: "ip", header: "IP", render: (c) => c.IP || "—" },
            { key: "date", header: t("common.date"), render: (c) => fmtDate(c.CreatedAt) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
