import { useState } from "react";
import { Search, Download } from "lucide-react";
import { useCall, fmtDate, downloadBase64 } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Input } from "components/ui/input";
import { Button } from "components/ui/button";
import { cn } from "lib/utils";

// Attempt tracking, split into two tabs by kind. The status set per tab also
// scopes the export, so XLSX/CSV match what's on screen.
const TABS = {
  enum: { labelKey: "attempts.tabEnum", statuses: ["User exists", "User does not exist"] },
  spray: { labelKey: "attempts.tabSpray", statuses: ["Invalid email or password", "User does not exist", "Account appears to be locked."] },
};

export default function Attempts() {
  const { t } = useI18n();
  const call = useCall();
  const [q, setQ] = useState("");
  const [search, setSearch] = useState("");
  const [tab, setTab] = useState("enum");
  const [statusFilter, setStatusFilter] = useState("all");

  const tabStatuses = TABS[tab].statuses;
  const statuses = statusFilter === "all" ? tabStatuses : [statusFilter];
  // The password-spray tab only lists actual password attempts (rows with a
  // password); the password-less existence verdicts belong to the enum tab.
  const hasPassword = tab === "spray";

  const { data, loading } = useAsync(
    () => call("tried_list", { campaign: 0, statuses, search, has_password: hasPassword, limit: 1000 }),
    [tab, statusFilter, search]
  );

  const statusLabel = (s) => ({
    "User exists": t("attempts.statusExists"),
    "User does not exist": t("attempts.statusNotExists"),
    "Invalid email or password": t("attempts.statusInvalid"),
    "Account appears to be locked.": t("attempts.statusLocked"),
    tried: t("attempts.statusTried"),
  }[s] || s);

  const exportAs = async (format) => {
    const r = await call("export_tried", { campaign: 0, statuses, search, has_password: hasPassword, format });
    downloadBase64(r.data, r.filename, r.content_type);
  };

  const selectTab = (k) => { setTab(k); setStatusFilter("all"); };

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

      <div className="flex gap-1 border-b border-border">
        {Object.entries(TABS).map(([k, v]) => (
          <button key={k} onClick={() => selectTab(k)}
            className={cn("px-4 py-2 text-sm font-medium border-b-2 -mb-px transition-colors",
              tab === k ? "border-primary text-foreground" : "border-transparent text-muted-foreground hover:text-foreground")}>
            {t(v.labelKey)}
          </button>
        ))}
      </div>

      <form className="flex flex-wrap items-center gap-2" onSubmit={(e) => { e.preventDefault(); setSearch(q); }}>
        <div className="relative max-w-md flex-1">
          <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input className="pl-9" placeholder={t("attempts.searchPlaceholder")} value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <select
          className="h-10 rounded-md border border-input bg-background px-3 text-sm"
          value={statusFilter}
          onChange={(e) => setStatusFilter(e.target.value)}
        >
          <option value="all">{t("attempts.allStatuses")}</option>
          {tabStatuses.map((s) => <option key={s} value={s}>{statusLabel(s)}</option>)}
        </select>
      </form>

      {loading ? <Spinner /> : (
        <Table
          rowKey={(row) => row.ID}
          empty={t("attempts.empty")}
          rowClass={(row) => (row.Status === "User does not exist" ? "text-muted-foreground" : "")}
          columns={[
            { key: "user", header: t("attempts.user"), render: (row) => `${row.Username}${row.Domain ? `@${row.Domain}` : ""}` },
            ...(tab === "spray" ? [{ key: "pass", header: t("attempts.password"), render: (row) => <code className="rounded bg-muted px-1.5 py-0.5 text-xs">{row.Password || "—"}</code> }] : []),
            { key: "date", header: t("attempts.dateTime"), render: (row) => fmtDate(row.CreatedAt) },
            { key: "status", header: t("common.status"), render: (row) => {
              const cls = row.Status === "User exists" ? "text-emerald-400"
                : row.Status === "Account appears to be locked." ? "text-amber-400"
                : undefined;
              return <span className={cls}>{statusLabel(row.Status)}</span>;
            } },
            { key: "ip", header: t("attempts.externalIp"), render: (row) => row.IP || "—" },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
