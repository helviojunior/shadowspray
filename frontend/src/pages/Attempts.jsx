import { useState } from "react";
import { Search, Download } from "lucide-react";
import { useCall, fmtDate, downloadBase64 } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Input } from "components/ui/input";
import { Button } from "components/ui/button";

// Password-attempt tracking: username/password/date/status/external IP + search.
export default function Attempts() {
  const { t } = useI18n();
  const call = useCall();
  const [q, setQ] = useState("");
  const [search, setSearch] = useState("");
  const { data, loading } = useAsync(() => call("tried_list", { campaign: 0, search, limit: 500 }), [search]);

  const exportAs = async (format) => {
    const r = await call("export_tried", { campaign: 0, search, format });
    downloadBase64(r.data, r.filename, r.content_type);
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("attempts.title")}
        subtitle={t("attempts.subtitle")}
        actions={
          <div className="flex gap-2">
            <Button size="sm" variant="outline" onClick={() => exportAs("xlsx")}><Download className="h-4 w-4" /> XLSX</Button>
            <Button size="sm" variant="outline" onClick={() => exportAs("csv")}><Download className="h-4 w-4" /> CSV</Button>
          </div>
        }
      />
      <form
        className="flex max-w-md items-center gap-2"
        onSubmit={(e) => { e.preventDefault(); setSearch(q); }}
      >
        <div className="relative flex-1">
          <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input className="pl-9" placeholder={t("attempts.searchPlaceholder")} value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
      </form>
      {loading ? <Spinner /> : (
        <Table
          rowKey={(t) => t.ID}
          empty={t("attempts.empty")}
          columns={[
            { key: "user", header: t("attempts.user"), render: (row) => `${row.Username}${row.Domain ? `@${row.Domain}` : ""}` },
            { key: "pass", header: t("attempts.password"), render: (row) => <code className="rounded bg-muted px-1.5 py-0.5 text-xs">{row.Password || "—"}</code> },
            { key: "date", header: t("attempts.dateTime"), render: (row) => fmtDate(row.CreatedAt) },
            { key: "status", header: t("common.status"), render: (row) => row.Status },
            { key: "ip", header: t("attempts.externalIp"), render: (row) => row.IP || "—" },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
