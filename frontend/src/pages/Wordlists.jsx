import { useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { Plus, Trash2, FileText, Upload, Link2, Search, ChevronUp } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Spinner, Badge, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Card, CardContent } from "components/ui/card";

// Largest file we load into the inline editor; bigger lists would freeze the
// browser (textarea + line-number gutter), so we refuse and tell the user.
const MAX_INLINE = 1024 * 1024; // 1 MB
// Largest file accepted for upload. Must stay within the server envelope limit
// (maxBody in pkg/server/server.go) once AES-GCM + base64url expand it (~1.34x).
const MAX_UPLOAD = 50 * 1024 * 1024; // 50 MB

function human(n) {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

export default function Wordlists() {
  const call = useCall();
  const navigate = useNavigate();
  const { t, tf } = useI18n();
  const { confirm, alert } = useDialog();
  const { data, loading, reload } = useAsync(() => call("wordlist_list"), []);
  const [source, setSource] = useState("upload");
  const [name, setName] = useState("");
  const [kind, setKind] = useState("users");
  const [url, setUrl] = useState("");
  const [content, setContent] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const [showForm, setShowForm] = useState(false);
  const fileRef = useRef(null);

  const pickFile = async (e) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (file.size > MAX_UPLOAD) {
      if (fileRef.current) fileRef.current.value = "";
      setErr(tf("wordlists.tooLargeUpload", { size: human(file.size), max: human(MAX_UPLOAD) }));
      return;
    }
    setErr("");
    if (!name) setName(file.name);
    setContent(await file.text());
  };
  const create = async (e) => {
    e.preventDefault();
    // Empty wordlist: allowed, but confirm it is intentional.
    if (source !== "url" && !content.trim()) {
      if (!(await confirm({ title: t("wordlists.confirmEmptyTitle"), message: t("wordlists.confirmEmpty") }))) return;
    }
    setBusy(true); setErr("");
    try {
      if (source === "url") await call("wordlist_create", { wordlist_name: name, wordlist_kind: kind, source: "url", url });
      else await call("wordlist_create", { wordlist_name: name, wordlist_kind: kind, source: "upload", content });
      setName(""); setUrl(""); setContent(""); setKind("users"); if (fileRef.current) fileRef.current.value = "";
      setShowForm(false);
      reload();
    } catch (e2) { setErr(e2.message || t("common.failed")); }
    finally { setBusy(false); }
  };
  // Open the inline editor, unless the file is too large to edit in the browser.
  const open = (w) => {
    if (w.Size > MAX_INLINE) {
      alert({ title: t("wordlists.tooLargeTitle"), message: tf("wordlists.tooLarge", { size: human(w.Size) }) });
      return;
    }
    navigate(`/resources/wordlists/${w.GUID}`);
  };
  const del = async (w) => {
    if (await confirm({ title: tf("wordlists.confirmDelete", { name: w.Name }), variant: "danger" })) {
      await call("wordlist_delete", { guid: w.GUID }); reload();
    }
  };
  const list = (data || []).filter((w) => !q || w.Name.toLowerCase().includes(q.toLowerCase()));

  return (
    <div className="space-y-6">
      <PageHeader title={t("wordlists.title")} subtitle={t("wordlists.subtitle")} actions={
        <Button size="sm" variant={showForm ? "outline" : "default"} onClick={() => setShowForm((v) => !v)}>
          {showForm ? <ChevronUp className="h-4 w-4" /> : <Plus className="h-4 w-4" />} {showForm ? t("common.close") : `${t("common.add")} ${t("wordlists.wordlist")}`}
        </Button>
      } />

      {showForm && (
      <Card>
        <div className="p-6">
          <h2 className="font-semibold">{t("wordlists.newWordlist")}</h2>
          <p className="mb-4 text-sm text-muted-foreground">{t("wordlists.newDesc")}</p>
          <form onSubmit={create} className="space-y-4">
            {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
            <div className="flex gap-2">
              <Button type="button" variant={source === "upload" ? "default" : "outline"} onClick={() => setSource("upload")}><Upload className="h-4 w-4" /> {t("wordlists.sourceUpload")}</Button>
              <Button type="button" variant={source === "url" ? "default" : "outline"} onClick={() => setSource("url")}><Link2 className="h-4 w-4" /> {t("wordlists.sourceUrl")}</Button>
            </div>
            <div className="grid gap-4 lg:grid-cols-3">
              <div className="space-y-1.5"><Label>{t("common.name")}</Label><Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t("wordlists.namePlaceholder")} required /></div>
              <div className="space-y-1.5">
                <Label>{t("wordlists.kind")}</Label>
                <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={kind} onChange={(e) => setKind(e.target.value)}>
                  <option value="users">{t("wordlists.kindUsers")}</option>
                  <option value="passwords">{t("wordlists.kindPasswords")}</option>
                  <option value="creds">{t("wordlists.kindCreds")}</option>
                </select>
              </div>
              {source === "url" ? (
                <div className="space-y-1.5"><Label>URL</Label><Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://.../wordlist.txt" /></div>
              ) : (
                <div className="space-y-1.5">
                  <Label>{t("wordlists.textFile")}</Label>
                  <input ref={fileRef} type="file" accept=".txt,text/plain" onChange={pickFile} className="block w-full text-sm" />
                  {content && <p className="text-xs text-muted-foreground">{tf("wordlists.linesLoaded", { n: content.split("\n").filter((l) => l.trim()).length })}</p>}
                </div>
              )}
            </div>
            <Button type="submit" loading={busy} disabled={!name || (source === "url" && !url)}><Plus className="h-4 w-4" /> {t("common.add")} {t("wordlists.wordlist")}</Button>
          </form>
        </div>
      </Card>
      )}

      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 p-6 pb-3">
          <div><h2 className="font-semibold">{t("wordlists.registered")}</h2><p className="text-sm text-muted-foreground">{tf("common.inSystem", { n: (data || []).length })}</p></div>
          <div className="relative w-full max-w-xs">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input className="pl-9" placeholder={t("common.searchByName")} value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
        </div>
        <CardContent>
          {loading ? <Spinner /> : (
            <Table
              rowKey={(w) => w.GUID}
              onRowClick={open}
              empty={t("wordlists.empty")}
              columns={[
                { key: "name", header: t("common.name"), render: (w) => <span className="inline-flex items-center gap-2 font-medium"><FileText className="h-4 w-4 text-muted-foreground" />{w.Name}</span> },
                { key: "kind", header: t("wordlists.kind"), render: (w) => {
                  const map = { passwords: { s: "running", l: t("wordlists.kindPasswords") }, creds: { s: "pending", l: t("wordlists.kindCreds") } };
                  const m = map[w.Kind] || { s: "healthy", l: t("wordlists.kindUsers") };
                  return <Badge status={m.s}>{m.l}</Badge>;
                } },
                { key: "source", header: t("wordlists.source"), render: (w) => <Badge status={w.Source === "url" ? "running" : w.Source === "inline" ? "pending" : "completed"}>{w.Source}</Badge> },
                { key: "lines", header: t("wordlists.lines"), render: (w) => w.Lines.toLocaleString() },
                { key: "size", header: t("wordlists.size"), render: (w) => human(w.Size) },
                { key: "url", header: "URL", render: (w) => (w.URL ? <span className="block max-w-xs truncate font-mono text-xs">{w.URL}</span> : "—") },
                { key: "date", header: t("wordlists.created"), render: (w) => fmtDate(w.CreatedAt) },
                { key: "act", header: "", render: (w) => <button className="text-red-500 hover:underline" onClick={(e) => { e.stopPropagation(); del(w); }} title={t("common.remove")}><Trash2 className="h-4 w-4" /></button> },
              ]}
              rows={list}
            />
          )}
        </CardContent>
      </Card>
    </div>
  );
}
