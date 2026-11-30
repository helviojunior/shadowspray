import { useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { ansiToSpans } from "lib/ansi";
import { PageHeader } from "components/common";

// Live Docker console (Jenkins style). Polls the encrypted long-tail: global by
// default, or a single job via ?job=<id>. Each line is labelled with its Docker
// instance id so concurrent containers stay distinguishable.
export default function Console() {
  const { t, tf } = useI18n();
  const call = useCall();
  const [params] = useSearchParams();
  const jobId = Number(params.get("job") || 0);
  const [lines, setLines] = useState([]);
  const [runningOnly, setRunningOnly] = useState(false);
  const afterRef = useRef(0);
  const boxRef = useRef(null);
  const atBottomRef = useRef(true);

  useEffect(() => {
    setLines([]);
    afterRef.current = 0;
    let alive = true;
    const tick = async () => {
      try {
        const chunks = jobId
          ? await call("console_tail", { job: jobId, after: afterRef.current, limit: 500 })
          : await call("console_global", { after: afterRef.current, running: runningOnly, limit: 500 });
        if (alive && chunks && chunks.length) {
          afterRef.current = chunks[chunks.length - 1].ID;
          setLines((prev) => [...prev, ...chunks].slice(-5000));
        }
      } catch { /* transient */ }
    };
    tick();
    const id = setInterval(tick, 2000);
    return () => { alive = false; clearInterval(id); };
  }, [call, jobId, runningOnly]);

  useEffect(() => {
    if (atBottomRef.current && boxRef.current) boxRef.current.scrollTop = boxRef.current.scrollHeight;
  }, [lines]);

  const onScroll = () => {
    const el = boxRef.current;
    if (!el) return;
    atBottomRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
  };

  const color = (stream) =>
    stream === "stderr" ? "text-red-400" : stream === "system" ? "text-cyan-400" : "text-foreground/80";

  return (
    <div className="flex h-[calc(100vh-120px)] flex-col space-y-4">
      <PageHeader
        title={jobId ? tf("console.titleJob", { id: jobId }) : t("console.title")}
        subtitle={jobId ? t("console.subtitleJob") : t("console.subtitle")}
        actions={
          !jobId && (
            <label className="flex items-center gap-2 text-sm text-muted-foreground">
              <input type="checkbox" checked={runningOnly} onChange={(e) => setRunningOnly(e.target.checked)} />
              {t("console.runningOnly")}
            </label>
          )
        }
      />
      <div
        ref={boxRef}
        onScroll={onScroll}
        className="min-h-0 flex-1 overflow-auto rounded-lg border border-border bg-black/90 p-3 font-mono text-xs leading-relaxed"
      >
        {lines.length === 0 ? (
          <div className="text-muted-foreground">{t("console.waiting")}</div>
        ) : (
          lines.map((l) => (
            <div key={l.ID} className={color(l.Stream)}>
              {!jobId && <span className="mr-2 text-fuchsia-400">[{(l.InstanceID || "----").slice(0, 8)}]</span>}
              <span className="whitespace-pre-wrap">{ansiToSpans(l.Chunk)}</span>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
