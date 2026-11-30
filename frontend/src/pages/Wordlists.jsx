import { useRef, useState } from "react";
import { Upload, Link2, Trash2, FileText } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { PageHeader, Table, Spinner, Badge, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Modal } from "components/ui/modal";

function human(n) {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

export default function Wordlists() {
  const call = useCall();
  const { data, loading, reload } = useAsync(() => call("wordlist_list"), []);
  const [mode, setMode] = useState(null); // "upload" | "url"
  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const [content, setContent] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const fileRef = useRef(null);

  const close = () => { setMode(null); setName(""); setUrl(""); setContent(""); setErr(""); };

  const pickFile = async (e) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (!name) setName(file.name);
    setContent(await file.text());
  };

  const submit = async () => {
    setBusy(true); setErr("");
    try {
      if (mode === "url") {
        await call("wordlist_create", { wordlist_name: name, source: "url", url });
      } else {
        await call("wordlist_create", { wordlist_name: name, source: "upload", content });
      }
      close(); reload();
    } catch (e2) {
      setErr(e2.message || "Falha");
    } finally { setBusy(false); }
  };

  const del = async (guid) => { await call("wordlist_delete", { guid }); reload(); };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Wordlists"
        subtitle="Listas de usuários/senhas — upload de arquivo ou download por URL"
        actions={
          <div className="flex gap-2">
            <Button size="sm" variant="outline" onClick={() => setMode("url")}><Link2 className="h-4 w-4" /> Por URL</Button>
            <Button size="sm" onClick={() => setMode("upload")}><Upload className="h-4 w-4" /> Upload</Button>
          </div>
        }
      />
      {loading ? <Spinner /> : (
        <Table
          rowKey={(w) => w.GUID}
          empty="Nenhuma wordlist. Faça upload ou importe por URL."
          columns={[
            { key: "name", header: "Nome", render: (w) => <span className="inline-flex items-center gap-2 font-medium"><FileText className="h-4 w-4 text-muted-foreground" />{w.Name}</span> },
            { key: "source", header: "Origem", render: (w) => <Badge status={w.Source === "url" ? "running" : "completed"}>{w.Source}</Badge> },
            { key: "lines", header: "Linhas", render: (w) => w.Lines.toLocaleString() },
            { key: "size", header: "Tamanho", render: (w) => human(w.Size) },
            { key: "url", header: "URL", render: (w) => w.URL ? <span className="block max-w-xs truncate font-mono text-xs">{w.URL}</span> : "—" },
            { key: "date", header: "Criada", render: (w) => fmtDate(w.CreatedAt) },
            { key: "act", header: "", render: (w) => <button className="text-red-500 hover:underline" onClick={() => del(w.GUID)}><Trash2 className="h-4 w-4" /></button> },
          ]}
          rows={data || []}
        />
      )}

      <Modal open={!!mode} onClose={close} title={mode === "url" ? "Importar wordlist por URL" : "Upload de wordlist"} size="md">
        <div className="space-y-3 text-left">
          {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
          <div className="space-y-1.5"><Label>Nome</Label><Input value={name} onChange={(e) => setName(e.target.value)} placeholder="ex.: senhas-comuns" /></div>
          {mode === "url" ? (
            <div className="space-y-1.5"><Label>URL</Label><Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://.../wordlist.txt" /></div>
          ) : (
            <div className="space-y-1.5">
              <Label>Arquivo de texto</Label>
              <input ref={fileRef} type="file" accept=".txt,text/plain" onChange={pickFile} className="block w-full text-sm" />
              {content && <p className="text-xs text-muted-foreground">{content.split("\n").filter((l) => l.trim()).length} linhas carregadas</p>}
            </div>
          )}
          <div className="flex justify-end gap-2 pt-2">
            <Button variant="outline" onClick={close}>Cancelar</Button>
            <Button loading={busy} onClick={submit} disabled={!name || (mode === "url" ? !url : !content)}>
              {mode === "url" ? "Importar" : "Enviar"}
            </Button>
          </div>
        </div>
      </Modal>
    </div>
  );
}
