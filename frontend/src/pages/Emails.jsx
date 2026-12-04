import { useState } from "react";
import { Search, Download, RefreshCw } from "lucide-react";
import { useCall, fmtDate, downloadBase64 } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Input } from "components/ui/input";
import { Button } from "components/ui/button";
import { Switch } from "components/ui/switch";
import { useToast } from "contexts/ToastContext";

// Reconciled per-e-mail roster: the single authoritative LAST status of each
// e-mail. The status filter maps one dropdown option to the raw DB status(es)
// it covers; the same set scopes the export so the download matches the screen.
const STATUS_OPTIONS = [
  { key: "valid", labelKey: "emails.statusValid", statuses: ["Valid credential"] },
  { key: "exists", labelKey: "emails.statusExists", statuses: ["User exists"] },
  { key: "notexists", labelKey: "emails.statusNotExists", statuses: ["User does not exist"] },
  { key: "unknown", labelKey: "emails.statusUnknown", statuses: ["unknown"] },
];

export default function Emails() {
  const { t, tf } = useI18n();
  const call = useCall();
  const toast = useToast();
  const [q, setQ] = useState("");
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [onlyValid, setOnlyValid] = useState(false); // only e-mails with a found credential
  const [reconciling, setReconciling] = useState(false);

  const statuses = statusFilter === "all" ? [] : (STATUS_OPTIONS.find((o) => o.key === statusFilter)?.statuses || []);

  const { data, loading, reload } = useAsync(
    () => call("email_status_list", { campaign: 0, statuses, search, only_valid: onlyValid, limit: 5000 }),
    [statusFilter, search, onlyValid]
  );

  const statusLabel = (s) => ({
    "Valid credential": t("emails.statusValid"),
    "User exists": t("emails.statusExists"),
    "User does not exist": t("emails.statusNotExists"),
    unknown: t("emails.statusUnknown"),
  }[s] || s);

  const sourceLabel = (s) => ({
    credential: t("emails.sourceCredential"),
    spray: t("emails.sourceSpray"),
    enum: t("emails.sourceEnum"),
  }[s] || "—");

  // Friendly label for the user-enumeration technique a verdict was produced with.
  const methodLabel = (m) => ({
    onedrive: "OneDrive",
    teams_photo: "Teams Photo",
    seamless_sso: "Seamless SSO",
  }[m] || (m || "—"));

  const exportAs = async (format) => {
    const r = await call("email_status_export", { campaign: 0, statuses, search, only_valid: onlyValid, format });
    downloadBase64(r.data, r.filename, r.content_type);
  };

  const reconcile = async () => {
    setReconciling(true);
    try {
      const r = await call("email_status_reconcile", {});
      toast.success(tf("emails.reconciled", { n: r.count }));
      reload();
    } catch (e) {
      toast.error(e.message || t("emails.reconcileError"));
    } finally {
      setReconciling(false);
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("emails.title")}
        subtitle={t("emails.subtitle")}
        actions={
          <div className="flex gap-2">
            <Button size="sm" onClick={reconcile} disabled={reconciling}>
              <RefreshCw className={"h-4 w-4" + (reconciling ? " animate-spin" : "")} />
              {reconciling ? t("emails.reconciling") : t("emails.reconcile")}
            </Button>
            <Button size="sm" variant="outline" onClick={() => exportAs("xlsx")}><Download className="h-4 w-4" /> XLSX</Button>
            <Button size="sm" variant="outline" onClick={() => exportAs("csv")}><Download className="h-4 w-4" /> CSV</Button>
          </div>
        }
      />

      <form className="flex flex-wrap items-center gap-2" onSubmit={(e) => { e.preventDefault(); setSearch(q); }}>
        <div className="relative max-w-md flex-1">
          <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input className="pl-9" placeholder={t("emails.searchPlaceholder")} value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <select
          className="h-10 rounded-md border border-input bg-background px-3 text-sm"
          value={statusFilter}
          onChange={(e) => setStatusFilter(e.target.value)}
        >
          <option value="all">{t("emails.allStatuses")}</option>
          {STATUS_OPTIONS.map((o) => <option key={o.key} value={o.key}>{t(o.labelKey)}</option>)}
        </select>
        <label className="inline-flex items-center gap-2 text-sm text-muted-foreground">
          <Switch checked={onlyValid} onChange={(v) => setOnlyValid(v)} />
          {t("emails.onlyValid")}
        </label>
      </form>

      {loading ? <Spinner /> : (
        <Table
          rowKey={(row) => row.ID}
          empty={t("emails.empty")}
          rowClass={(row) => (row.Status === "User does not exist" ? "text-muted-foreground" : "")}
          columns={[
            { key: "user", header: t("emails.user"), render: (row) => row.Email },
            { key: "method", header: t("emails.method"), render: (row) => methodLabel(row.Method) },
            { key: "source", header: t("emails.source"), render: (row) => sourceLabel(row.Source) },
            { key: "date", header: t("emails.dateTime"), render: (row) => fmtDate(row.LastSeen) },
            { key: "status", header: t("common.status"), render: (row) => {
              const s = row.Status;
              const cls = s === "User exists" ? "text-emerald-400"
                : s === "Account appears to be locked." ? "text-amber-400"
                : undefined;
              return <span className={s === "Valid credential" ? "font-semibold text-emerald-400" : cls}>{statusLabel(s)}</span>;
            } },
            { key: "ip", header: t("emails.externalIp"), render: (row) => row.IP || "—" },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
