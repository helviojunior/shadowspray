import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { ArrowLeft, Copy, Check, FileText } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { Spinner } from "components/common";
import { Button } from "components/ui/button";

// Inline wordlist editor, modelled on the NullOps PastePad pad: a line-numbered
// text area with debounced auto-save (2s after the last keystroke) plus Ctrl/Cmd+S
// to save immediately. The server flips the wordlist's source to "inline" on save.
const AUTOSAVE_MS = 2000;

export default function WordlistEdit() {
  const { guid } = useParams();
  const call = useCall();
  const navigate = useNavigate();
  const { t, tf } = useI18n();

  const [wl, setWl] = useState(null);
  const [content, setContent] = useState("");
  const [loaded, setLoaded] = useState(false);
  const [loadErr, setLoadErr] = useState("");
  // clean | pending | saving | error
  const [status, setStatus] = useState("clean");
  const [copied, setCopied] = useState(false);

  const savedRef = useRef(""); // last successfully-saved content
  const contentRef = useRef(""); // latest content (for post-save comparison)
  const taRef = useRef(null);
  const gutterRef = useRef(null);
  contentRef.current = content;

  // Load the wordlist content once.
  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const r = await call("wordlist_get", { guid });
        if (!alive) return;
        setWl(r);
        setContent(r.content || "");
        savedRef.current = r.content || "";
        setLoaded(true);
      } catch (e) {
        if (alive) setLoadErr(e.message || t("common.failed"));
      }
    })();
    return () => { alive = false; };
  }, [call, guid, t]);

  const save = useCallback(async (text) => {
    setStatus("saving");
    try {
      await call("wordlist_update", { guid, content: text });
      savedRef.current = text;
      setStatus(contentRef.current === text ? "clean" : "pending");
    } catch {
      setStatus("error");
    }
  }, [call, guid]);

  // Debounced auto-save: fire AUTOSAVE_MS after the last change.
  useEffect(() => {
    if (!loaded) return;
    if (content === savedRef.current) { setStatus("clean"); return; }
    setStatus("pending");
    const id = setTimeout(() => save(content), AUTOSAVE_MS);
    return () => clearTimeout(id);
  }, [content, loaded, save]);

  // Ctrl/Cmd+S saves immediately.
  useEffect(() => {
    const onKey = (e) => {
      if ((e.ctrlKey || e.metaKey) && (e.key === "s" || e.key === "S")) {
        e.preventDefault();
        if (content !== savedRef.current) save(content);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [content, save]);

  const gutter = useMemo(() => {
    const n = content.length ? content.split("\n").length : 1;
    const out = new Array(n);
    for (let i = 0; i < n; i++) out[i] = i + 1;
    return out.join("\n");
  }, [content]);

  // Flush a final save if the user navigates away with unsaved changes (the
  // debounce timer would otherwise be cancelled on unmount). Fire-and-forget.
  useEffect(() => () => {
    if (contentRef.current !== savedRef.current) {
      call("wordlist_update", { guid, content: contentRef.current }).catch(() => {});
    }
  }, [call, guid]);

  const syncScroll = () => {
    if (gutterRef.current && taRef.current) gutterRef.current.scrollTop = taRef.current.scrollTop;
  };

  const copy = async () => {
    try { await navigator.clipboard.writeText(content); setCopied(true); setTimeout(() => setCopied(false), 1500); } catch { /* ignore */ }
  };

  const statusText =
    status === "saving" ? t("wordlistEdit.saving")
    : status === "error" ? t("wordlistEdit.saveError")
    : status === "pending" ? t("wordlistEdit.pending")
    : t("wordlistEdit.synced");
  const statusColor = status === "error" ? "text-red-400" : status === "pending" ? "text-amber-400" : "text-muted-foreground";

  if (loadErr) {
    return (
      <div className="space-y-4">
        <Button size="sm" variant="outline" onClick={() => navigate("/resources/wordlists")}><ArrowLeft className="h-4 w-4" /> {t("common.back")}</Button>
        <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{loadErr}</div>
      </div>
    );
  }
  if (!loaded) return <Spinner />;

  return (
    <div className="flex h-[calc(100vh-7rem)] flex-col gap-3">
      {/* Header — name, autosave status + char count, actions */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <FileText className="h-5 w-5 text-muted-foreground" />
          <div>
            <div className="font-semibold leading-tight">{wl?.name}</div>
            <div className={`text-xs ${statusColor}`}>
              {statusText} · {tf("wordlistEdit.chars", { n: content.length })} · {tf("wordlistEdit.lines", { n: content.length ? content.split("\n").length : 0 })}
            </div>
          </div>
        </div>
        <div className="flex gap-2">
          <Button size="sm" variant="outline" onClick={() => navigate("/resources/wordlists")}><ArrowLeft className="h-4 w-4" /> {t("common.back")}</Button>
          <Button size="sm" variant="outline" onClick={copy}>{copied ? <Check className="h-4 w-4 text-emerald-400" /> : <Copy className="h-4 w-4" />} {copied ? t("wordlistEdit.copied") : t("common.copy")}</Button>
        </div>
      </div>

      {/* Line-numbered editor */}
      <div className="flex min-h-0 flex-1 overflow-hidden rounded-lg border border-border bg-card">
        <pre
          ref={gutterRef}
          aria-hidden
          className="m-0 select-none overflow-hidden py-3 pl-3 pr-2 text-right font-mono text-sm leading-6 text-muted-foreground/60"
        >{gutter}</pre>
        <textarea
          ref={taRef}
          value={content}
          onChange={(e) => setContent(e.target.value)}
          onScroll={syncScroll}
          spellCheck={false}
          autoComplete="off"
          autoCapitalize="off"
          autoCorrect="off"
          wrap="off"
          className="min-h-0 flex-1 resize-none bg-transparent px-3 py-3 font-mono text-sm leading-6 text-foreground outline-none"
        />
      </div>
    </div>
  );
}
