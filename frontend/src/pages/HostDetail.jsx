import { useCallback, useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { Pencil, Activity, Trash2, RefreshCw, Hammer, Loader2, CheckCircle, XCircle } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { cn } from "lib/utils";

function human(n) {
  if (!n) return "—";
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

const TABS = [
  { id: "overview", label: "Visão geral" },
  { id: "images", label: "Imagens" },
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
    if (await confirm({ title: `Remover o host “${host.Name}”?`, variant: "danger" })) {
      await call("host_delete", { guid });
      navigate("/hosts");
    }
  };
  const delImage = async (ref) => {
    if (await confirm({ title: `Remover a imagem ${ref}?`, variant: "danger" })) {
      await call("host_remove_image", { guid, image: ref });
      loadImages();
    }
  };

  if (loading || !host) return <Spinner />;

  return (
    <div className="space-y-6">
      <PageHeader
        title={host.Name}
        subtitle={`${host.Kind} · ${host.Endpoint || "(DOCKER_HOST/socket)"}`}
        actions={
          <div className="flex gap-2">
            <Button size="sm" variant="outline" onClick={check}><Activity className="h-4 w-4" /> Checar</Button>
            <Link to={`/hosts/${guid}/edit`}><Button size="sm" variant="outline"><Pencil className="h-4 w-4" /> Editar</Button></Link>
            <Button size="sm" variant="destructive" onClick={del}><Trash2 className="h-4 w-4" /> Remover</Button>
          </div>
        }
      />

      {/* Tab bar */}
      <div className="flex gap-1 border-b border-border">
        {TABS.map((t) => (
          <button
            key={t.id}
            onClick={() => setTab(t.id)}
            className={cn(
              "px-4 py-2 text-sm font-medium border-b-2 -mb-px transition-colors",
              tab === t.id ? "border-primary text-foreground" : "border-transparent text-muted-foreground hover:text-foreground"
            )}
          >
            {t.label}
          </button>
        ))}
      </div>

      {tab === "overview" && (
        <div className="grid gap-5 rounded-lg border border-border bg-card p-6 sm:grid-cols-2 lg:grid-cols-3">
          <Field label="Status"><Badge status={host.Status} /></Field>
          <Field label="Tipo">{host.Kind}</Field>
          <Field label="Endpoint"><code className="text-xs">{host.Endpoint || "(DOCKER_HOST/socket)"}</code></Field>
          <Field label="Docker">{host.Version || "—"}</Field>
          <Field label="Imagem pronta">{host.ImageReady ? "sim" : "não"}</Field>
          <Field label="Habilitado">{host.Enabled ? "sim" : "não"}</Field>
          <Field label="Último check">{fmtDate(host.LastCheck)}</Field>
          <Field label="Criado">{fmtDate(host.CreatedAt)}</Field>
        </div>
      )}

      {tab === "images" && (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-3">
            <Button size="sm" variant="outline" onClick={loadImages}><RefreshCw className={cn("h-4 w-4", imgLoading && "animate-spin")} /> Check images</Button>
            <Button size="sm" onClick={startBuild} disabled={build?.status === "building"}><Hammer className="h-4 w-4" /> Build image</Button>
            <label className="flex items-center gap-2 text-sm text-muted-foreground">
              <input type="checkbox" checked={removeOld} onChange={(e) => setRemoveOld(e.target.checked)} /> remover antigas após build
            </label>
          </div>

          <div className="overflow-x-auto rounded-lg border border-border">
            <table className="w-full text-sm">
              <thead>
                <tr className="border-b border-border bg-muted/40 text-left text-xs uppercase tracking-wide text-muted-foreground">
                  <th className="px-3 py-2 font-medium">Imagem</th>
                  <th className="px-3 py-2 font-medium">Tamanho</th>
                  <th className="px-3 py-2 font-medium">Status</th>
                  <th className="px-3 py-2"></th>
                </tr>
              </thead>
              <tbody>
                {/* Inline build row (visible while building / just finished) */}
                {build && build.status !== "idle" && (
                  <tr className="border-b border-border/60 bg-amber-500/5">
                    <td className="px-3 py-2 font-mono text-xs">{build.image || "shadowspray/trevorspray"}</td>
                    <td className="px-3 py-2">—</td>
                    <td className="px-3 py-2">
                      {build.status === "building" && <span className="inline-flex items-center gap-1 text-blue-500"><Loader2 className="h-4 w-4 animate-spin" /> Building…</span>}
                      {build.status === "done" && <span className="inline-flex items-center gap-1 text-green-500"><CheckCircle className="h-4 w-4" /> Concluído{build.removed?.length ? ` (${build.removed.length} antigas removidas)` : ""}</span>}
                      {build.status === "error" && <span className="inline-flex items-center gap-1 text-red-500"><XCircle className="h-4 w-4" /> Erro: {build.error}</span>}
                    </td>
                    <td className="px-3 py-2"></td>
                  </tr>
                )}
                {images === null ? (
                  <tr><td colSpan={4} className="px-3 py-6 text-center"><Spinner className="mx-auto" /></td></tr>
                ) : images.length === 0 ? (
                  <tr><td colSpan={4} className="px-3 py-6 text-center text-sm text-muted-foreground">Nenhuma imagem shadowspray/* neste host.</td></tr>
                ) : (
                  images.map((im) => (
                    <tr key={im.id} className="border-b border-border/60 last:border-0 hover:bg-accent/40">
                      <td className="px-3 py-2 font-mono text-xs">{(im.tags || []).join(", ") || im.id.slice(7, 19)}</td>
                      <td className="px-3 py-2">{human(im.size)}</td>
                      <td className="px-3 py-2"><span className="text-green-500">presente</span></td>
                      <td className="px-3 py-2 text-right">
                        {(im.tags || []).map((t) => (
                          <button key={t} className="text-red-500 hover:underline" onClick={() => delImage(t)} title="Remover"><Trash2 className="h-4 w-4" /></button>
                        ))}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
