import { useState } from "react";
import { Download, ChevronRight, ChevronDown, Terminal, Info } from "lucide-react";
import { useCall, fmtDate, downloadBase64 } from "lib/ss";
import { useI18n } from "i18n";
import { ansiToSpans } from "lib/ansi";
import { PageHeader, Spinner, Badge, Empty, useAsync } from "components/common";
import { Secret, useSecrets, maskSecretsIn } from "contexts/SecretsContext";
import { Button } from "components/ui/button";

export default function Credentials() {
  const { t } = useI18n();
  const call = useCall();
  const { data, loading } = useAsync(() => call("cred_list", { campaign: 0 }), []);
  const [open, setOpen] = useState(null); // expanded credential ID

  const exportAs = async (format) => {
    const r = await call("export_valid", { campaign: 0, format });
    downloadBase64(r.data, r.filename, r.content_type);
  };

  const rows = data || [];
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
      {loading ? <Spinner /> : rows.length === 0 ? <Empty>{t("credentials.empty")}</Empty> : (
        <div className="overflow-x-auto rounded-lg border border-border">
          <table className="w-full text-sm">
            <thead>
              <tr className="border-b border-border bg-muted/40 text-left text-xs uppercase tracking-wide text-muted-foreground">
                <th className="w-8 px-3 py-2"></th>
                <th className="px-3 py-2 font-medium">{t("credentials.user")}</th>
                <th className="px-3 py-2 font-medium">{t("credentials.password")}</th>
                <th className="px-3 py-2 font-medium">IP</th>
                <th className="px-3 py-2 font-medium">{t("common.date")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((c) => (
                <CredRow key={c.ID} c={c} expanded={open === c.ID} onToggle={() => setOpen(open === c.ID ? null : c.ID)} t={t} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

function CredRow({ c, expanded, onToggle, t }) {
  const { show } = useSecrets();
  const email = `${c.Username}${c.Domain ? `@${c.Domain}` : ""}`;
  const details = [
    [t("credentials.user"), email],
    [t("credentials.password"), <Secret value={c.Password} />],
    [t("credentials.externalIp"), c.IP || "—"],
    ["Tor", c.IsTor ? <Badge status="running">Tor</Badge> : t("common.no")],
    [t("credentials.instance"), c.InstanceID || "—"],
    [t("credentials.campaign"), c.CampaignID ? `#${c.CampaignID}` : "—"],
    [t("common.date"), fmtDate(c.CreatedAt)],
  ];
  return (
    <>
      <tr className="cursor-pointer border-b border-border/60 last:border-0 hover:bg-accent/40" onClick={onToggle}>
        <td className="px-3 py-2 text-muted-foreground">{expanded ? <ChevronDown className="h-4 w-4" /> : <ChevronRight className="h-4 w-4" />}</td>
        <td className="px-3 py-2 font-medium">{email}</td>
        <td className="px-3 py-2"><code className="rounded bg-muted px-1.5 py-0.5 text-xs"><Secret value={c.Password} /></code></td>
        <td className="px-3 py-2 font-mono text-xs">{c.IP || "—"}</td>
        <td className="px-3 py-2">{fmtDate(c.CreatedAt)}</td>
      </tr>
      {expanded && (
        <tr className="border-b border-border/60 bg-card/40">
          <td colSpan={5} className="px-4 py-4">
            <div className="grid gap-4 lg:grid-cols-[minmax(260px,340px)_1fr]">
              {/* Acquisition details */}
              <div>
                <div className="mb-2 inline-flex items-center gap-1.5 text-xs font-medium text-muted-foreground"><Info className="h-3.5 w-3.5" /> {t("credentials.detailsTitle")}</div>
                <table className="w-full overflow-hidden rounded-md border border-border text-sm">
                  <tbody>
                    {details.map(([k, v], i) => (
                      <tr key={i} className="border-b border-border/60 last:border-0">
                        <td className="w-32 bg-muted/30 px-3 py-1.5 align-top text-xs font-medium text-muted-foreground">{k}</td>
                        <td className="px-3 py-1.5 font-mono text-xs break-all">{v}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {/* Console log for this user */}
              <div className="min-w-0">
                <div className="mb-2 inline-flex items-center gap-1.5 text-xs font-medium text-muted-foreground"><Terminal className="h-3.5 w-3.5" /> {t("credentials.logTitle")}</div>
                {c.Log && c.Log.trim() ? (
                  <pre className="max-h-96 overflow-auto whitespace-pre-wrap break-all rounded-md border border-border bg-[#0b0e14] p-3 font-mono text-[12px] leading-relaxed">
                    {maskSecretsIn(c.Log, c.Password, show).split("\n").map((ln, i) => <div key={i}>{ansiToSpans(ln)}</div>)}
                  </pre>
                ) : (
                  <div className="rounded-md border border-border bg-[#0b0e14] p-3 text-xs text-muted-foreground">{t("credentials.noLog")}</div>
                )}
                {c.InstanceID && (
                  <a
                    href={`/console/instance/${encodeURIComponent(c.InstanceID)}`}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="mt-1.5 inline-block text-xs text-muted-foreground/60 transition-colors hover:text-primary hover:underline"
                    onClick={(e) => e.stopPropagation()}
                  >
                    {t("credentials.viewFullLog")}
                  </a>
                )}
              </div>
            </div>
          </td>
        </tr>
      )}
    </>
  );
}
