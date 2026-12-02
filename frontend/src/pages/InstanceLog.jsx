import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { ansiToSpans } from "lib/ansi";
import { PageHeader, Spinner } from "components/common";

// Full console output of a single Docker instance (opened in a new tab from the
// Credentials "view full log" link). Static snapshot — the run is finished.
export default function InstanceLog() {
  const { instance } = useParams();
  const call = useCall();
  const { t, tf } = useI18n();
  const [lines, setLines] = useState(null);

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const r = await call("console_instance", { instance, limit: 20000 });
        if (alive) setLines(r || []);
      } catch {
        if (alive) setLines([]);
      }
    })();
    return () => { alive = false; };
  }, [call, instance]);

  const color = (stream) =>
    stream === "stderr" ? "text-red-400" : stream === "system" ? "text-cyan-400" : "text-foreground/90";

  return (
    <div className="flex h-[calc(100vh-7rem)] flex-col gap-3">
      <PageHeader title={t("instanceLog.title")} subtitle={tf("instanceLog.subtitle", { id: instance })} />
      {lines === null ? <Spinner /> : (
        <div className="min-h-0 flex-1 overflow-auto whitespace-pre-wrap break-all rounded-lg border border-border bg-[#0b0e14] p-3 font-mono text-[12px] leading-relaxed">
          {lines.length === 0 ? (
            <div className="text-muted-foreground">{t("instanceLog.empty")}</div>
          ) : (
            // One block per stored chunk (each is a single line since the
            // orchestrator splits output at ingestion) so every line breaks on
            // its own — a trailing newline is no longer stored to rely on.
            lines.map((l) => <div key={l.ID} className={color(l.Stream)}>{ansiToSpans(l.Chunk)}</div>)
          )}
        </div>
      )}
    </div>
  );
}
