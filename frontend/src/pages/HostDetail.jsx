import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { Pencil, Activity, Trash2, RefreshCw, Hammer, Loader2, CheckCircle, XCircle, Play, TerminalSquare } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { cn } from "lib/utils";
import { Switch } from "components/ui/switch";

function human(n) {
  if (!n) return "—";
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

const TABS = [
  { id: "overview", labelKey: "hostDetail.tabOverview" },
  { id: "images", labelKey: "hostDetail.tabImages" },
];

function Field({ label, children }) {
  return (
    <div className="space-y-1">
      <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{label}</div>
      <div className="text-sm">{children}</div>
    </div>
  );
}

export default function HostDetail() {
  const { guid } = useParams();
  const navigate = useNavigate();
  const call = useCall();
  const { t, tf } = useI18n();
  const { confirm } = useDialog();
  const [tab, setTab] = useState("overview");
  const { data: host, loading, reload } = useAsync(() => call("host_get", { guid }), [guid]);

  // images
  const [images, setImages] = useState(null);
  const [imgLoading, setImgLoading] = useState(false);
  const loadImages = useCallback(async () => {
    setImgLoading(true);
    try { setImages(await call("host_images", { guid })); } catch { setImages([]); }
    finally { setImgLoading(false); }
  }, [call, guid]);

  // build status polling
  const [build, setBuild] = useState(null); // {status, image, error, removed}
  const [removeOld, setRemoveOld] = useState(true);
  const pollRef = useRef(null);
  const poll = useCallback(() => {
    pollRef.current = setInterval(async () => {
      try {
        const s = await call("host_build_status", { guid });
        setBuild(s);
        if (s.status === "done" || s.status === "error") {
          clearInterval(pollRef.current);
          loadImages();
          reload();
        }
      } catch { /* keep polling */ }
    }, 2000);
  }, [call, guid, loadImages, reload]);

  useEffect(() => { if (tab === "images" && images === null) loadImages(); }, [tab, images, loadImages]);
  useEffect(() => () => clearInterval(pollRef.current), []);

  const startBuild = async () => {
    setBuild({ status: "building" });
    await call("host_build", { guid, remove_old: removeOld });
    poll();
  };
  const check = async () => { await call("host_check", { guid }); setTimeout(reload, 1500); };
  const del = async () => {
    if (await confirm({ title: tf("hostDetail.confirmDeleteHost", { name: host.Name }), variant: "danger" })) {
      await call("host_delete", { guid });
      navigate("/hosts");
    }
  };
  const delImage = async (ref) => {
    if (await confirm({ title: tf("hostDetail.confirmDeleteImage", { ref }), variant: "danger" })) {
      await call("host_remove_image", { guid, image: ref });
      loadImages();
    }
  };

  // Run test: launch the smoke-test container and show its output below the list.
  const [testing, setTesting] = useState(false);
  const [testRes, setTestRes] = useState(null); // { ok, output }
  const runTest = async () => {
    setTesting(true); setTestRes(null);
    try {
      const r = await call("host_test", { guid });
      setTestRes({ ok: !!r.ok, output: r.output || "" });
    } catch (e) {
      setTestRes({ ok: false, output: e.message || t("common.failed") });
    } finally { setTesting(false); }
  };

  if (loading || !host) return <Spinner />;

  return (
    <div className="space-y-6">
      <PageHeader
        title={host.Name}
        subtitle={`${host.Kind} · ${host.Endpoint || "(DOCKER_HOST/socket)"}`}
        actions={
          <div className="flex gap-2">
            <Button size="sm" variant="outline" onClick={check}><Activity className="h-4 w-4" /> {t("hostDetail.check")}</Button>
            <Link to={`/hosts/${guid}/edit`}><Button size="sm" variant="outline"><Pencil className="h-4 w-4" /> {t("common.edit")}</Button></Link>
            <Button size="sm" variant="destructive" onClick={del}><Trash2 className="h-4 w-4" /> {t("common.remove")}</Button>
          </div>
        }
      />

      {/* Tab bar */}
      <div className="flex gap-1 border-b border-border">
        {TABS.map((tb) => (
          <button
            key={tb.id}
            onClick={() => setTab(tb.id)}
            className={cn(
              "px-4 py-2 text-sm font-medium border-b-2 -mb-px transition-colors",
              tab === tb.id ? "border-primary text-foreground" : "border-transparent text-muted-foreground hover:text-foreground"
            )}
          >
            {t(tb.labelKey)}
          </button>
        ))}
      </div>

      {tab === "overview" && (
        <div className="grid gap-5 rounded-lg border border-border bg-card p-6 sm:grid-cols-2 lg:grid-cols-3">
          <Field label={t("common.status")}><Badge status={host.Status} /></Field>
          <Field label={t("common.type")}>{host.Kind}</Field>
          <Field label="Endpoint"><code className="text-xs">{host.Endpoint || "(DOCKER_HOST/socket)"}</code></Field>
          <Field label="Docker">{host.Version || "—"}</Field>
          <Field label={t("hostDetail.imageReady")}>{host.ImageReady ? t("common.yes") : t("common.no")}</Field>
          <Field label={t("common.enabled")}>{host.Enabled ? t("common.yes") : t("common.no")}</Field>
          <Field label={t("hostDetail.lastCheck")}>{fmtDate(host.LastCheck)}</Field>
          <Field label={t("common.created")}>{fmtDate(host.CreatedAt)}</Field>
        </div>
      )}

      {tab === "images" && (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-3">
            <Button size="sm" variant="outline" onClick={loadImages}><RefreshCw className={cn("h-4 w-4", imgLoading && "animate-spin")} /> {t("hostDetail.checkImages")}</Button>
            <Button size="sm" onClick={startBuild} disabled={build?.status === "building"}><Hammer className="h-4 w-4" /> {t("hostDetail.buildImage")}</Button>
            <Button size="sm" variant="outline" onClick={runTest} loading={testing} disabled={testing}><Play className="h-4 w-4" /> {t("hostDetail.runTest")}</Button>
            <label className="flex items-center gap-2 text-sm text-muted-foreground">
              <Switch checked={removeOld} onChange={(v) => setRemoveOld(v)} /> {t("hostDetail.removeOldAfterBuild")}
            </label>
          </div>

          <div className="overflow-x-auto rounded-lg border border-border">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-border bg-muted/40 text-left text-xs uppercase tracking-wide text-muted-foreground">
                  <th className="px-3 py-2 font-medium">{t("hostDetail.image")}</th>
                  <th className="px-3 py-2 font-medium">{t("hostDetail.size")}</th>
                  <th className="px-3 py-2 font-medium">{t("common.status")}</th>
                  <th className="px-3 py-2"></th>
                </tr>
              </thead>
              <tbody>
                {/* Inline build row (visible while building / just finished) */}
                {build && build.status !== "idle" && (
                  <>
                    <tr className="border-b border-border/60 bg-amber-500/5">
                      <td className="px-3 py-2 font-mono text-xs">{build.image || "shadowspray/trevorspray"}</td>
                      <td className="px-3 py-2">—</td>
                      <td className="px-3 py-2">
                        {build.status === "building" && <span className="inline-flex items-center gap-1 text-blue-500"><Loader2 className="h-4 w-4 animate-spin" /> {t("hostDetail.building")}</span>}
                        {build.status === "done" && <span className="inline-flex items-center gap-1 text-green-500"><CheckCircle className="h-4 w-4" /> {t("hostDetail.done")}{build.removed?.length ? tf("hostDetail.oldRemoved", { n: build.removed.length }) : ""}</span>}
                        {build.status === "error" && <span className="inline-flex items-center gap-1 text-red-500"><XCircle className="h-4 w-4" /> {t("hostDetail.error")}: {build.error}</span>}
                      </td>
                      <td className="px-3 py-2"></td>
                    </tr>
                    {build.status === "error" && build.debug && (
                      <tr className="border-b border-border/60 bg-red-500/5">
                        <td colSpan={4} className="px-3 py-2">
                          <details open className="text-xs">
                            <summary className="cursor-pointer select-none text-red-400">{t("hostDetail.debugOutput")}</summary>
                            <pre className="mt-2 max-h-80 overflow-auto whitespace-pre-wrap break-all rounded bg-black/40 p-3 font-mono text-[11px] leading-relaxed text-muted-foreground">{build.debug}</pre>
                          </details>
                        </td>
                      </tr>
                    )}
                  </>
                )}
                {images === null ? (
                  <tr><td colSpan={4} className="px-3 py-6 text-center"><Spinner className="mx-auto" /></td></tr>
                ) : images.length === 0 ? (
                  <tr><td colSpan={4} className="px-3 py-6 text-center text-sm text-muted-foreground">{t("hostDetail.noImages")}</td></tr>
                ) : (
                  // One row per tag (a single image can carry several version
                  // tags, e.g. 0.1.56 and 0.1.57); untagged images show a short id.
                  images.flatMap((im) => {
                    const tags = im.tags && im.tags.length ? im.tags : [im.id.slice(7, 19)];
                    return tags.map((tag) => {
                      const tagged = !!(im.tags && im.tags.includes(tag));
                      return (
                        <tr key={`${im.id}|${tag}`} className="border-b border-border/60 last:border-0 hover:bg-accent/40">
                          <td className="px-3 py-2 font-mono text-xs">{tag}</td>
                          <td className="px-3 py-2">{human(im.size)}</td>
                          <td className="px-3 py-2"><span className="text-green-500">{t("hostDetail.present")}</span></td>
                          <td className="px-3 py-2 text-right">
                            {tagged && <button className="text-red-500 hover:underline" onClick={() => delImage(tag)} title={t("common.remove")}><Trash2 className="h-4 w-4" /></button>}
                          </td>
                        </tr>
                      );
                    });
                  })
                )}
              </tbody>
            </table>
          </div>

          {/* Run-test console — output of the smoke-test container. */}
          {(testing || testRes) && (
            <div className="rounded-lg border border-border bg-card">
              <div className="flex items-center justify-between border-b border-border px-3 py-2 text-xs">
                <span className="inline-flex items-center gap-2 font-medium">
                  <TerminalSquare className="h-4 w-4" /> {t("hostDetail.testConsole")}
                  {testing && <Loader2 className="h-3.5 w-3.5 animate-spin text-muted-foreground" />}
                  {!testing && testRes && (testRes.ok
                    ? <span className="inline-flex items-center gap-1 text-emerald-400"><CheckCircle className="h-3.5 w-3.5" /> {t("hostDetail.testOk")}</span>
                    : <span className="inline-flex items-center gap-1 text-red-400"><XCircle className="h-3.5 w-3.5" /> {t("hostDetail.testFailed")}</span>)}
                </span>
                {testRes && <button className="text-muted-foreground hover:text-foreground" onClick={() => setTestRes(null)}>{t("common.close")}</button>}
              </div>
              <pre className="max-h-80 overflow-auto whitespace-pre-wrap break-all px-3 py-3 font-mono text-[11px] leading-relaxed text-muted-foreground">{testing ? t("hostDetail.testRunning") : testRes?.output}</pre>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
