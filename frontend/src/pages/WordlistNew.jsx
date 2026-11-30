import { useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { Upload, Link2 } from "lucide-react";
import { useCall } from "lib/ss";
import { PageHeader } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";

export default function WordlistNew() {
  const call = useCall();
  const navigate = useNavigate();
  const [source, setSource] = useState("upload"); // upload | url
  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const [content, setContent] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const fileRef = useRef(null);

  const pickFile = async (e) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (!name) setName(file.name);
    setContent(await file.text());
  };

  const submit = async (e) => {
    e.preventDefault();
    setBusy(true); setErr("");
    try {
      if (source === "url") await call("wordlist_create", { wordlist_name: name, source: "url", url });
      else await call("wordlist_create", { wordlist_name: name, source: "upload", content });
      navigate("/resources/wordlists");
    } catch (e2) { setErr(e2.message || "Falha"); }
    finally { setBusy(false); }
  };

  return (
    <div className="space-y-6">
      <PageHeader title="Nova wordlist" subtitle="Upload de arquivo texto ou download por URL" />
      <form onSubmit={submit} className="space-y-5">
        {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
        <div className="flex gap-2">
          <Button type="button" variant={source === "upload" ? "default" : "outline"} onClick={() => setSource("upload")}><Upload className="h-4 w-4" /> Upload</Button>
          <Button type="button" variant={source === "url" ? "default" : "outline"} onClick={() => setSource("url")}><Link2 className="h-4 w-4" /> Por URL</Button>
        </div>
        <div className="space-y-1.5 max-w-xl"><Label>Nome</Label><Input value={name} onChange={(e) => setName(e.target.value)} placeholder="ex.: senhas-comuns" required /></div>
        {source === "url" ? (
          <div className="space-y-1.5 max-w-xl"><Label>URL</Label><Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://.../wordlist.txt" /></div>
        ) : (
          <div className="space-y-1.5">
            <Label>Arquivo de texto</Label>
            <input ref={fileRef} type="file" accept=".txt,text/plain" onChange={pickFile} className="block w-full text-sm" />
            {content && <p className="text-xs text-muted-foreground">{content.split("\n").filter((l) => l.trim()).length} linhas carregadas</p>}
          </div>
        )}
        <div className="flex gap-2">
          <Button type="submit" loading={busy} disabled={!name || (source === "url" ? !url : !content)}>{source === "url" ? "Importar" : "Enviar"}</Button>
          <Button type="button" variant="outline" onClick={() => navigate("/resources/wordlists")}>Cancelar</Button>
        </div>
      </form>
    </div>
  );
}
