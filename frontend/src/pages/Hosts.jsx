import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { Plus, Activity, Trash2, Hammer, Boxes, Pencil } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Modal } from "components/ui/modal";

function human(n) {
  if (!n) return "—";
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  if (n < 1024 * 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  return `${(n / 1024 / 1024 / 1024).toFixed(2)} GB`;
}

export default function Hosts() {
  const call = useCall();
  const navigate = useNavigate();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("host_list"), []);

  // build & images modals (not forms: a confirmation and a view)
  const [buildHost, setBuildHost] = useState(null);
  const [removeOld, setRemoveOld] = useState(true);
  const [imagesHost, setImagesHost] = useState(null);
  const [images, setImages] = useState(null);

  const check = async (guid) => { await call("host_check", { guid }); setTimeout(reload, 1500); };
  const del = async (h) => {
    if (await confirm({ title: `Remover o host “${h.Name}”?`, variant: "danger" })) {
      await call("host_delete", { guid: h.GUID });
      reload();
    }
  };
  const openImages = async (host) => {
    setImagesHost(host); setImages(null);
    try { setImages(await call("host_images", { guid: host.GUID })); } catch { setImages([]); }
  };
  const delImage = async (ref) => {
    if (await confirm({ title: `Remover a imagem ${ref}?`, variant: "danger" })) {
      await call("host_remove_image", { guid: imagesHost.GUID, image: ref });
      openImages(imagesHost);
    }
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
        actions={<Link to="/hosts/new"><Button size="sm"><Plus className="h-4 w-4" /> Adicionar host</Button></Link>}
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(h) => h.GUID}
          onRowClick={(h) => navigate(`/hosts/${h.GUID}/edit`)}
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
                <div className="flex gap-2" onClick={(e) => e.stopPropagation()}>
                  <button className="text-blue-500 hover:underline" onClick={() => check(h.GUID)} title="Checar"><Activity className="h-4 w-4" /></button>
                  <Link className="text-foreground/70 hover:text-foreground" to={`/hosts/${h.GUID}/edit`} title="Editar"><Pencil className="h-4 w-4" /></Link>
                  <button className="text-amber-500 hover:underline" onClick={() => { setBuildHost(h); setRemoveOld(true); }} title="Build imagem"><Hammer className="h-4 w-4" /></button>
                  <button className="text-cyan-500 hover:underline" onClick={() => openImages(h)} title="Imagens"><Boxes className="h-4 w-4" /></button>
                  <button className="text-red-500 hover:underline" onClick={() => del(h)} title="Remover"><Trash2 className="h-4 w-4" /></button>
                </div>
              ),
            },
          ]}
          rows={data || []}
        />
      )}

      {/* build (confirmation) */}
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

      {/* images (view) */}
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
