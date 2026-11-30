import { useEffect, useRef, useState } from "react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { ansiToSpans } from "lib/ansi";
import { PageHeader } from "components/common";
import { cn } from "lib/utils";

// Sentinel chunk for the synthetic "container finished" line (translated at render).
const FINISHED_MARK = "\u0000finished";

// Live Docker console: the aggregated output of the containers currently
// running. A tab bar switches between "Todos" (all active containers) and a
// single container (instance). Historical per-job output is NOT here — it lives
// inside each job (Jobs → open a job).
export default function Console() {
  const { t } = useI18n();
  const call = useCall();
  const [lines, setLines] = useState([]);
  const [instances, setInstances] = useState([]);
  const [tab, setTab] = useState("all"); // "all" | instanceId
  const afterRef = useRef(0);
  const boxRef = useRef(null);
  const atBottomRef = useRef(true);
  const prevInstances = useRef([]);

  // Poll the running-only global tail + the live instance list.
  useEffect(() => {
    let alive = true;
    const tick = async () => {
      try {
        const [chunks, insts] = await Promise.all([
          call("console_global", { after: afterRef.current, running: true, limit: 500 }),
          call("console_instances"),
        ]);
        if (!alive) return;
        if (chunks && chunks.length) {
          afterRef.current = chunks[chunks.length - 1].ID;
          setLines((prev) => [...prev, ...chunks].slice(-5000));
        }
        const now = insts || [];
        // A container that was running and is no longer listed has finished:
        // append a synthetic "finished" marker as its last console line (the
        // running-only tail drops a completed job's own final line).
        const gone = prevInstances.current.filter((i) => !now.includes(i));
        if (gone.length) {
          setLines((prev) => [
            ...prev,
            ...gone.map((i) => ({ ID: `fin:${i}:${Date.now()}`, InstanceID: i, Stream: "finished", Chunk: FINISHED_MARK })),
          ]);
        }
        prevInstances.current = now;
        setInstances(now);
      } catch { /* transient */ }
    };
    tick();
    const id = setInterval(tick, 2000);
    return () => { alive = false; clearInterval(id); };
  }, [call]);

  // If the selected instance is no longer running, fall back to "all".
  useEffect(() => {
    if (tab !== "all" && !instances.includes(tab)) setTab("all");
  }, [instances, tab]);

  const shown = tab === "all" ? lines : lines.filter((l) => l.InstanceID === tab);

  useEffect(() => {
    if (atBottomRef.current && boxRef.current) boxRef.current.scrollTop = boxRef.current.scrollHeight;
  }, [shown]);

  const onScroll = () => {
    const el = boxRef.current;
    if (!el) return;
    atBottomRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
  };

  const color = (stream) =>
    stream === "finished" ? "text-emerald-400" : stream === "stderr" ? "text-red-400" : stream === "system" ? "text-cyan-400" : "text-foreground/80";

  const TabBtn = ({ id, label }) => (
    <button
      onClick={() => setTab(id)}
      className={cn(
        "whitespace-nowrap rounded-md px-3 py-1.5 text-xs font-medium transition-colors",
        tab === id ? "bg-primary/20 text-primary" : "text-muted-foreground hover:bg-muted hover:text-foreground"
      )}
    >
      {label}
    </button>
  );

  return (
    <div className="flex h-[calc(100vh-120px)] flex-col space-y-4">
      <PageHeader title={t("console.title")} subtitle={t("console.subtitleActive")} />

      <div className="flex flex-wrap items-center gap-1.5">
        <TabBtn id="all" label={t("console.allContainers")} />
        {instances.map((i) => (
          <TabBtn key={i} id={i} label={i.slice(0, 8)} />
        ))}
        {instances.length === 0 && (
          <span className="px-2 text-xs text-muted-foreground">{t("console.noActive")}</span>
        )}
      </div>

      <div
        ref={boxRef}
        onScroll={onScroll}
        className="min-h-0 flex-1 overflow-auto rounded-lg border border-border bg-black/90 p-3 font-mono text-xs leading-relaxed"
      >
        {shown.length === 0 ? (
          <div className="text-muted-foreground">{t("console.waiting")}</div>
        ) : (
          shown.map((l) => (
            <div key={l.ID} className={color(l.Stream)}>
              {tab === "all" && <span className="mr-2 text-fuchsia-400">[{(l.InstanceID || "----").slice(0, 8)}]</span>}
              <span className="whitespace-pre-wrap">{l.Chunk === FINISHED_MARK ? `✓ ${t("console.containerFinished")}` : ansiToSpans(l.Chunk)}</span>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
