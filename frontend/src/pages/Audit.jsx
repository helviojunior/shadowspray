import { useState } from "react";
import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, Table, Spinner, useAsync } from "components/common";

// Outbound HTTP audit trail. Filterable by Docker instance id.
export default function Audit() {
  const call = useCall();
  const { t } = useI18n();
  const [instance, setInstance] = useState("");
  const { data: instances } = useAsync(() => call("audit_instances"), []);
  const { data, loading } = useAsync(() => call("audit_list", { instance, limit: 500 }), [instance]);

  return (
    <div className="space-y-6">
      <PageHeader title={t("audit.title")} subtitle={t("audit.subtitle")} />
      <select
        className="h-10 w-full max-w-md rounded-md border border-input bg-background px-3 text-sm"
        value={instance}
        onChange={(e) => setInstance(e.target.value)}
      >
        <option value="">{t("audit.allInstances")}</option>
        {(instances || []).map((i) => <option key={i} value={i}>{i.slice(0, 12)}</option>)}
      </select>
      {loading ? <Spinner /> : (
        <Table
          rowKey={(c) => c.ID}
          empty={t("audit.empty")}
          columns={[
            { key: "instance", header: t("audit.instance"), render: (c) => <span className="font-mono text-xs text-fuchsia-400">{(c.InstanceID || "—").slice(0, 10)}</span> },
            { key: "provider", header: t("audit.provider"), render: (c) => c.Provider || "—" },
            { key: "method", header: t("audit.method"), render: (c) => c.Method },
            { key: "url", header: t("audit.url"), render: (c) => <span className="block max-w-xs truncate font-mono text-xs">{c.URL}</span> },
            { key: "status", header: t("common.status"), render: (c) => c.StatusCode || "—" },
            { key: "ms", header: t("audit.ms"), render: (c) => c.DurationMS || "—" },
            { key: "date", header: t("common.date"), render: (c) => fmtDate(c.CreatedAt) },
          ]}
          rows={data || []}
        />
      )}
    </div>
  );
}
