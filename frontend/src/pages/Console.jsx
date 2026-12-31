import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { SprayCan, Users, KeyRound, Radar, Box, ShieldCheck } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { ansiToSpans } from "lib/ansi";
import { PageHeader } from "components/common";
import { cn } from "lib/utils";

// Sentinel chunk for the synthetic "container finished" line (translated at render).
const FINISHED_MARK = "\u0000finished";

// Per-campaign-mode icon + color, used to label each instance tab with the kind
// of job it is running (spray / user-enum / credential / tenant-recon).
const MODE_META = {
  spray: { Icon: SprayCan, cls: "text-blue-400" },
  credential: { Icon: KeyRound, cls: "text-emerald-400" },
  "user-enum": { Icon: Users, cls: "text-amber-400" },
  "tenant-recon": { Icon: Radar, cls: "text-fuchsia-400" },
  "mfa-check": { Icon: ShieldCheck, cls: "text-emerald-400" },
};
const modeMeta = (m) => MODE_META[m] || { Icon: Box, cls: "text-muted-foreground" };

// "All <mode>" category tabs: each aggregates every instance of one campaign
// mode, and is shown only when at least one such instance is present. The id is
// prefixed so it never collides with an instance id (a UUID).
const CATEGORY_MODES = ["spray", "user-enum", "credential"];
const CATEGORY_PREFIX = "mode:";
const CATEGORY_LABEL = { spray: "allSpray", "user-enum": "allUserEnum", credential: "allCredential" };

// Docker console. Two modes:
//  - live (default): aggregated output of containers running NOW, with instance
//    tabs and a synthetic "finished" marker when a container leaves.
//  - history (?campaign=<id>): the full stored output of one campaign.
export default function Console() {
  const { t, tf } = useI18n();
  const call = useCall();
  const [params] = useSearchParams();
  const campaignId = Number(params.get("campaign") || 0);
  const history = campaignId > 0;

  const [lines, setLines] = useState([]);
  const [instances, setInstances] = useState([]);
  const [modes, setModes] = useState({}); // instanceId -> campaign mode
  const [tab, setTab] = useState("all"); // "all" | instanceId
  const afterRef = useRef(0);
  const boxRef = useRef(null);
  const atBottomRef = useRef(true);
  const prevInstances = useRef([]);

  // Reset when switching between campaigns/modes.
  useEffect(() => { setLines([]); setInstances([]); setModes({}); setTab("all"); afterRef.current = 0; prevInstances.current = []; }, [campaignId]);

  useEffect(() => {
    let alive = true;
    const tick = async () => {
      try {
        if (history) {
          const chunks = await call("console_global", { after: afterRef.current, campaign: campaignId, limit: 1000 });
          if (alive && chunks && chunks.length) {
            afterRef.current = chunks[chunks.length - 1].ID;
            setLines((prev) => [...prev, ...chunks]);
          }
          return;
        }
        const [chunks, insts] = await Promise.all([
          call("console_global", { after: afterRef.current, running: true, limit: 500 }),
          call("console_instances"),
        ]);
        if (!alive) return;
        if (chunks && chunks.length) {
          afterRef.current = chunks[chunks.length - 1].ID;
          setLines((prev) => [...prev, ...chunks].slice(-5000));
        }
        // console_instances now returns [{instance, mode, campaign, name}].
        const infos = insts || [];
        const now = infos.map((i) => i.instance);
        if (infos.length) {
          setModes((prev) => {
            const next = { ...prev };
            for (const i of infos) next[i.instance] = i.mode;
            return next;
          });
        }
        const gone = prevInstances.current.filter((i) => !now.includes(i));
        if (gone.length) {
          setLines((prev) => [
            ...prev,
            ...gone.map((i) => ({ ID: `fin:${i}:${Date.now()}`, InstanceID: i, Stream: "finished", Chunk: FINISHED_MARK })),
          ]);
        }
        prevInstances.current = now;
        // Keep the tab order FIXED: preserve the order instances first appeared
        // (drop finished ones, append new ones at the end) instead of adopting
        // the backend's ever-changing order, which made the tabs rotate.
        setInstances((prev) => {
          const survivors = prev.filter((i) => now.includes(i));
          const added = now.filter((i) => !prev.includes(i));
          return added.length || survivors.length !== prev.length ? [...survivors, ...added] : prev;
        });
      } catch { /* transient */ }
    };
    tick();
    const id = setInterval(tick, 2000);
    return () => { alive = false; clearInterval(id); };
  }, [call, history, campaignId]);

  // Tabs: live uses the running-instance list; history derives them from the lines.
  const lineInstances = useMemo(
    () => [...new Set(lines.map((l) => l.InstanceID).filter(Boolean))],
    [lines]
  );
  const tabInstances = history ? lineInstances : instances;

  // Campaign modes present among the current instances — drives which "All
  // <mode>" category tabs are shown (one per mode that has at least one
  // instance). Derived from the known mode of every instance that has output.
  const presentModes = useMemo(() => {
    const s = new Set();
    for (const l of lines) {
      const m = modes[l.InstanceID];
      if (m) s.add(m);
    }
    return s;
  }, [lines, modes]);
  const categoryTabs = useMemo(() => CATEGORY_MODES.filter((m) => presentModes.has(m)), [presentModes]);

  useEffect(() => {
    if (tab === "all") return;
    if (tab.startsWith(CATEGORY_PREFIX)) {
      if (!presentModes.has(tab.slice(CATEGORY_PREFIX.length))) setTab("all");
      return;
    }
    if (!tabInstances.includes(tab)) setTab("all");
  }, [tabInstances, presentModes, tab]);

  const shown = useMemo(() => {
    if (tab === "all") return lines;
    if (tab.startsWith(CATEGORY_PREFIX)) {
      const m = tab.slice(CATEGORY_PREFIX.length);
      return lines.filter((l) => modes[l.InstanceID] === m);
    }
    return lines.filter((l) => l.InstanceID === tab);
  }, [tab, lines, modes]);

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

  const TabBtn = ({ id, label, mode, title }) => {
    const meta = mode ? modeMeta(mode) : null;
    const Icon = meta?.Icon;
    return (
      <button
        onClick={() => setTab(id)}
        title={title ?? (mode ? `${t(`console.mode_${mode}`) || mode} · ${id}` : undefined)}
        className={cn(
          "inline-flex items-center gap-1.5 whitespace-nowrap border-b-2 -mb-px px-3 py-2 text-sm font-medium transition-colors",
          tab === id ? "border-primary text-foreground" : "border-transparent text-muted-foreground hover:text-foreground"
        )}
      >
        {Icon && <Icon className={cn("h-3.5 w-3.5", meta.cls)} />}
        {label}
      </button>
    );
  };

  return (
    <div className="flex h-[calc(100vh-120px)] flex-col space-y-4">
      <PageHeader
        title={history ? t("console.historyTitle") : t("console.title")}
        subtitle={history ? tf("console.historySubtitle", { id: campaignId }) : t("console.subtitleActive")}
      />

      <div className="flex flex-wrap items-center gap-x-1 border-b border-border">
        <TabBtn id="all" label={t("console.allContainers")} />
        {categoryTabs.map((m) => (
          <TabBtn
            key={`${CATEGORY_PREFIX}${m}`}
            id={`${CATEGORY_PREFIX}${m}`}
            label={t(`console.${CATEGORY_LABEL[m]}`)}
            mode={m}
            title={t(`console.${CATEGORY_LABEL[m]}`)}
          />
        ))}
        {tabInstances.map((i) => (
          <TabBtn key={i} id={i} label={i.slice(0, 8)} mode={modes[i]} />
        ))}
        {!history && tabInstances.length === 0 && (
          <span className="px-2 text-xs text-muted-foreground">{t("console.noActive")}</span>
        )}
      </div>

      <div
        ref={boxRef}
        onScroll={onScroll}
        className="min-h-0 flex-1 overflow-auto rounded-lg border border-border bg-black/90 p-3 font-mono text-xs leading-relaxed"
      >
        {shown.length === 0 ? (
          <div className="text-muted-foreground">{history ? t("console.noHistory") : t("console.waiting")}</div>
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
