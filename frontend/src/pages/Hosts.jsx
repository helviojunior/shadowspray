import { useState } from "react";
import { Plus, Activity, Trash2, Hammer, Boxes } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Modal } from "components/ui/modal";

function human(n) {
  if (!n) return "—";
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

export default function Hosts() {
  const call = useCall();
  const { data, loading, reload } = useAsync(() => call("host_list"), []);
  const [open, setOpen] = useState(false);
  const [f, setF] = useState({ host_name: "", kind: "remote", endpoint: "", tls_ca: "", tls_cert: "", tls_key: "", enabled: true });
  const [busy, setBusy] = useState(false);
  const set = (k, v) => setF((p) => ({ ...p, [k]: v }));

  // build & images modals
  const [buildHost, setBuildHost] = useState(null);
  const [removeOld, setRemoveOld] = useState(true);
  const [imagesHost, setImagesHost] = useState(null);
  const [images, setImages] = useState(null);

  const create = async () => {
    setBusy(true);
    try { await call("host_create", f); setOpen(false); setF({ host_name: "", kind: "remote", endpoint: "", tls_ca: "", tls_cert: "", tls_key: "", enabled: true }); reload(); }
    finally { setBusy(false); }
  };
  const check = async (guid) => { await call("host_check", { guid }); setTimeout(reload, 1500); };
  const del = async (guid) => { await call("host_delete", { guid }); reload(); };

  const openImages = async (host) => {
    setImagesHost(host); setImages(null);
    try { setImages(await call("host_images", { guid: host.GUID })); } catch { setImages([]); }
  };
  const delImage = async (ref) => {
    await call("host_remove_image", { guid: imagesHost.GUID, image: ref });
    openImages(imagesHost);
  };
  const doBuild = async () => {
    await call("host_build", { guid: buildHost.GUID, remove_old: removeOld });
    setBuildHost(null);
    setTimeout(reload, 2000);
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Docker"
        subtitle="Hosts Docker, build das imagens versionadas (shadowspray/*:versão) e limpeza"
        actions={<Button size="sm" onClick={() => setOpen(true)}><Plus className="h-4 w-4" /> Adicionar host</Button>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(h) => h.GUID}
          empty="Nenhum host configurado."
          columns={[
            { key: "name", header: "Nome", render: (h) => <span className="font-medium">{h.Name}</span> },
            { key: "kind", header: "Tipo", render: (h) => h.Kind },
            { key: "endpoint", header: "Endpoint", render: (h) => <code className="text-xs">{h.Endpoint || "(DOCKER_HOST/socket)"}</code> },
            { key: "status", header: "Status", render: (h) => <Badge status={h.Status} /> },
            { key: "image", header: "Imagem", render: (h) => (h.ImageReady ? "pronta" : "—") },
            { key: "ver", header: "Docker", render: (h) => h.Version || "—" },
            { key: "check", header: "Último check", render: (h) => fmtDate(h.LastCheck) },
            {
              key: "act", header: "", render: (h) => (
                <div className="flex gap-2">
                  <button className="text-blue-500 hover:underline" onClick={() => check(h.GUID)} title="Checar"><Activity className="h-4 w-4" /></button>
                  <button className="text-amber-500 hover:underline" onClick={() => { setBuildHost(h); setRemoveOld(true); }} title="Build imagem"><Hammer className="h-4 w-4" /></button>
                  <button className="text-cyan-500 hover:underline" onClick={() => openImages(h)} title="Imagens"><Boxes className="h-4 w-4" /></button>
                  <button className="text-red-500 hover:underline" onClick={() => del(h.GUID)} title="Remover"><Trash2 className="h-4 w-4" /></button>
                </div>
              ),
            },
          ]}
          rows={data || []}
        />
      )}

      {/* create host */}
      <Modal open={open} onClose={() => setOpen(false)} title="Adicionar Docker host" size="lg">
        <div className="space-y-3 text-left">
          <div className="space-y-1.5"><Label>Nome</Label><Input value={f.host_name} onChange={(e) => set("host_name", e.target.value)} /></div>
          <div className="space-y-1.5">
            <Label>Tipo</Label>
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={f.kind} onChange={(e) => set("kind", e.target.value)}>
              <option value="local">Local (socket / DOCKER_HOST)</option>
              <option value="remote">Remoto (tcp/http)</option>
            </select>
          </div>
          <div className="space-y-1.5"><Label>Endpoint</Label><Input value={f.endpoint} onChange={(e) => set("endpoint", e.target.value)} placeholder={f.kind === "local" ? "(em branco = socket/DOCKER_HOST)" : "tcp://10.0.0.5:2376"} /></div>
          {f.kind === "remote" && (
            <div className="grid gap-2">
              <textarea className="h-20 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" placeholder="TLS CA (PEM, opcional)" value={f.tls_ca} onChange={(e) => set("tls_ca", e.target.value)} />
              <textarea className="h-20 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" placeholder="TLS cert (PEM, opcional)" value={f.tls_cert} onChange={(e) => set("tls_cert", e.target.value)} />
              <textarea className="h-20 w-full rounded-md border border-input bg-background p-2 font-mono text-xs" placeholder="TLS key (PEM, opcional)" value={f.tls_key} onChange={(e) => set("tls_key", e.target.value)} />
            </div>
          )}
          <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={f.enabled} onChange={(e) => set("enabled", e.target.checked)} /> Habilitado</label>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={() => setOpen(false)}>Cancelar</Button>
            <Button loading={busy} onClick={create}>Adicionar</Button>
          </div>
        </div>
      </Modal>

      {/* build image */}
      <Modal open={!!buildHost} onClose={() => setBuildHost(null)} title="Build da imagem" size="md">
        <div className="space-y-3 text-left text-sm">
          <p>Buildar a imagem do sprayer (<code>shadowspray/trevorspray:&lt;versão&gt;</code>) no host <b>{buildHost?.Name}</b>. O build roda em background.</p>
          <label className="flex items-center gap-2"><input type="checkbox" checked={removeOld} onChange={(e) => setRemoveOld(e.target.checked)} /> Remover imagens antigas (outras versões) após o build</label>
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={() => setBuildHost(null)}>Cancelar</Button>
            <Button onClick={doBuild}>Iniciar build</Button>
          </div>
        </div>
      </Modal>

      {/* images */}
      <Modal open={!!imagesHost} onClose={() => setImagesHost(null)} title={`Imagens — ${imagesHost?.Name || ""}`} size="xl">
        <div className="text-left">
          {images === null ? <Spinner /> : images.length === 0 ? (
            <p className="text-sm text-muted-foreground">Nenhuma imagem shadowspray/* neste host.</p>
          ) : (
            <table className="w-full text-sm">
              <thead><tr className="text-left text-xs uppercase text-muted-foreground"><th className="py-1">Imagem</th><th>Tamanho</th><th></th></tr></thead>
              <tbody>
                {images.map((im) => (
                  <tr key={im.id} className="border-t border-border/60">
                    <td className="py-1 font-mono text-xs">{(im.tags || []).join(", ") || im.id.slice(7, 19)}</td>
                    <td>{human(im.size)}</td>
                    <td className="text-right">
                      {(im.tags || []).map((t) => (
                        <button key={t} className="text-red-500 hover:underline" onClick={() => delImage(t)} title="Remover"><Trash2 className="h-4 w-4" /></button>
                      ))}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </Modal>
    </div>
  );
}
