import { useEffect, useMemo, useRef, useState } from "react";
import { Pause, Play, Trash2, ArrowDownToLine } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { useDialog } from "contexts/DialogContext";
import { PageHeader } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { cn } from "lib/utils";

// Application logs (orchestrator / server), tailed from the in-memory ring
// buffer the backend keeps. Useful to see why jobs/containers behave as they do.
const LEVELS = [
  { key: "debug", label: "DEBUG", cls: "text-muted-foreground" },
  { key: "info", label: "INFO", cls: "text-sky-400" },
  { key: "warn", label: "WARN", cls: "text-amber-400" },
  { key: "error", label: "ERROR", cls: "text-red-400" },
  { key: "fatal", label: "FATAL", cls: "text-red-500" },
];
const LEVEL_CLS = Object.fromEntries(LEVELS.map((l) => [l.key, l.cls]));

export default function LogsView() {
  const { t } = useI18n();
  const call = useCall();
  const { confirm } = useDialog();

  const [lines, setLines] = useState([]);
  const [paused, setPaused] = useState(false);
  const [q, setQ] = useState("");
  const [levels, setLevels] = useState({}); // {level: true} active filters; empty = all
  const afterRef = useRef(0);
  const pausedRef = useRef(false);
  const boxRef = useRef(null);
  const atBottomRef = useRef(true);
  pausedRef.current = paused;

  useEffect(() => {
    let alive = true;
    const tick = async () => {
      if (pausedRef.current) return;
      try {
        const r = await call("logs_tail", { after: afterRef.current, limit: 1000 });
        const entries = (r && r.entries) || [];
        if (alive && entries.length) {
          afterRef.current = entries[entries.length - 1].id;
          setLines((prev) => [...prev, ...entries].slice(-5000));
        }
      } catch { /* keep polling */ }
    };
    tick();
    const id = setInterval(tick, 1500);
    return () => { alive = false; clearInterval(id); };
  }, [call]);

  // Autoscroll to the bottom unless the user scrolled up.
  useEffect(() => {
    if (atBottomRef.current && boxRef.current) boxRef.current.scrollTop = boxRef.current.scrollHeight;
  }, [lines]);
  const onScroll = () => {
    const el = boxRef.current;
    if (el) atBottomRef.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
  };

  const toggleLevel = (k) => setLevels((m) => ({ ...m, [k]: !m[k] }));
  const anyLevel = Object.values(levels).some(Boolean);
  const shown = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return lines.filter((e) =>
      (!anyLevel || levels[e.level]) &&
      (!needle || e.text.toLowerCase().includes(needle)),
    );
  }, [lines, q, levels, anyLevel]);

  const clear = async () => {
    if (await confirm({ title: t("logs.confirmClear") })) {
      await call("logs_clear", {});
      setLines([]);
    }
  };
  const jumpBottom = () => {
    atBottomRef.current = true;
    if (boxRef.current) boxRef.current.scrollTop = boxRef.current.scrollHeight;
  };

  return (
    <div className="flex h-[calc(100vh-7rem)] flex-col gap-4">
      <PageHeader
        title={t("logs.title")}
        subtitle={t("logs.subtitle")}
        actions={
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="outline" onClick={() => setPaused((p) => !p)}>
              {paused ? <Play className="h-4 w-4" /> : <Pause className="h-4 w-4" />} {paused ? t("logs.resume") : t("logs.pause")}
            </Button>
            <Button size="sm" variant="outline" onClick={clear}><Trash2 className="h-4 w-4" /> {t("logs.clear")}</Button>
          </div>
        }
      />

      <div className="flex flex-wrap items-center gap-2">
        {LEVELS.map((l) => (
          <button
            key={l.key}
            onClick={() => toggleLevel(l.key)}
            className={cn(
              "rounded-md border px-2 py-1 text-xs font-medium transition-colors",
              levels[l.key] ? "border-primary bg-primary/10" : "border-border bg-card hover:bg-accent/40",
              l.cls,
            )}
          >{l.label}</button>
        ))}
        <Input className="h-8 max-w-xs" placeholder={t("logs.filter")} value={q} onChange={(e) => setQ(e.target.value)} />
        <span className="text-xs text-muted-foreground">{t("logs.count").replace("{n}", shown.length)}</span>
      </div>

      <div className="relative min-h-0 flex-1">
        <div
          ref={boxRef}
          onScroll={onScroll}
          className="h-full overflow-auto rounded-lg border border-border bg-[#0b0e14] p-3 font-mono text-[12px] leading-relaxed"
        >
          {shown.length === 0 ? (
            <div className="py-8 text-center text-sm text-muted-foreground">{t("logs.empty")}</div>
          ) : (
            shown.map((e) => (
              <div key={e.id} className={cn("whitespace-pre-wrap break-all", LEVEL_CLS[e.level] || "text-foreground/90")}>
                {e.text}
              </div>
            ))
          )}
        </div>
        {!atBottomRef.current && (
          <button onClick={jumpBottom} className="absolute bottom-3 right-3 rounded-full border border-border bg-card p-2 shadow-md hover:bg-accent/40" title={t("logs.toBottom")}>
            <ArrowDownToLine className="h-4 w-4" />
          </button>
        )}
      </div>
    </div>
  );
}
