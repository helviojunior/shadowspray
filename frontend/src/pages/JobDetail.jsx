import { useEffect, useRef, useState } from "react";
import { useParams, Link } from "react-router-dom";
import { ArrowLeft, RotateCcw } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { ansiToSpans } from "lib/ansi";
import { PageHeader, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";

// Per-job history console: the full stored output of one job (not just what's
// running). Reached from the Jobs table. Keeps polling while the job runs.
export default function JobDetail() {
  const { id } = useParams();
  const jobId = Number(id);
  const call = useCall();
  const { t, tf } = useI18n();
  const { data: job, reload } = useAsync(() => call("job_get", { id: jobId }), [jobId]);
  const [lines, setLines] = useState([]);
  const afterRef = useRef(0);
  const boxRef = useRef(null);
  const atBottomRef = useRef(true);

  const running = job?.Status === "running" || job?.Status === "pending";

  useEffect(() => {
    let alive = true;
    const tick = async () => {
      try {
        const chunks = await call("console_tail", { job: jobId, after: afterRef.current, limit: 1000 });
        if (alive && chunks && chunks.length) {
          afterRef.current = chunks[chunks.length - 1].ID;
          setLines((prev) => [...prev, ...chunks]);
        }
      } catch { /* transient */ }
    };
    tick();
    const iv = setInterval(() => { tick(); if (running) reload(); }, 2000);
    return () => { alive = false; clearInterval(iv); };
  }, [call, jobId, running, reload]);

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

  const retry = async () => { await call("job_retry", { id: jobId }); reload(); };

  if (!job) return <Spinner />;

  return (
    <div className="flex h-[calc(100vh-120px)] flex-col space-y-4">
      <PageHeader
        title={job.TargetFile || tf("jobDetail.title", { id: jobId })}
        subtitle={tf("jobDetail.subtitle", { instance: job.InstanceID ? job.InstanceID.slice(0, 8) : "—", ip: job.SrcIP || "—" })}
        actions={
          <div className="flex items-center gap-2">
            <Link to="/jobs"><Button size="sm" variant="outline"><ArrowLeft className="h-4 w-4" /> {t("jobDetail.back")}</Button></Link>
            {(job.Status === "failed" || job.Status === "cancelled") && (
              <Button size="sm" onClick={retry}><RotateCcw className="h-4 w-4" /> {t("jobs.retry")}</Button>
            )}
          </div>
        }
      />
      <div className="flex items-center gap-3 text-sm text-muted-foreground">
        <Badge status={job.Status} />
        <span>{tf("jobDetail.attempt", { n: job.Attempt })}</span>
        <span>{fmtDate(job.CreatedAt)}</span>
      </div>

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
              <span className="whitespace-pre-wrap">{ansiToSpans(l.Chunk)}</span>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
