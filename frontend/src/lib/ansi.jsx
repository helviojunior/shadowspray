// Minimal ANSI SGR -> React spans converter, for the live Docker console.
// Handles reset, bold/dim, and 16-color foregrounds (the colors TrevorSpray and
// most CLIs emit). Background and unsupported codes are ignored gracefully.

const FG = {
  30: "#3f3f46", 31: "#ef4444", 32: "#22c55e", 33: "#eab308",
  34: "#3b82f6", 35: "#d946ef", 36: "#06b6d4", 37: "#d4d4d4",
  90: "#6b7280", 91: "#f87171", 92: "#4ade80", 93: "#facc15",
  94: "#60a5fa", 95: "#e879f9", 96: "#22d3ee", 97: "#ffffff",
};

// eslint-disable-next-line no-control-regex
const ANSI_RE = /\u001b\[([0-9;]*)m/g;

// AnsiOutput renders raw program output as a <pre>, parsing/colorizing ANSI SGR
// escapes (so TrevorSpray/Docker output never shows literal "[37m[39;49;00m"
// garbage). Use it everywhere raw tool output is displayed.
export function AnsiOutput({ text, className = "" }) {
  return (
    <pre className={`overflow-auto whitespace-pre-wrap break-words font-mono leading-relaxed ${className}`}>
      {ansiToSpans(text)}
    </pre>
  );
}

// ansiToSpans turns a string with ANSI escapes into an array of styled <span>s.
export function ansiToSpans(text) {
  if (!text) return null;
  // Drop carriage returns (progress redraws) so lines don't duplicate oddly.
  text = text.replace(/\r/g, "");
  if (!text.includes("\u001b[")) return text; // fast path: no ANSI

  const out = [];
  let last = 0;
  let style = {};
  let key = 0;
  const push = (t) => { if (t) out.push(<span key={key++} style={{ ...style }}>{t}</span>); };

  ANSI_RE.lastIndex = 0;
  let m;
  while ((m = ANSI_RE.exec(text)) !== null) {
    push(text.slice(last, m.index));
    last = m.index + m[0].length;
    const codes = m[1].split(";").filter((s) => s !== "").map(Number);
    if (codes.length === 0) codes.push(0);
    for (const c of codes) {
      if (c === 0) style = {};
      else if (c === 1) style = { ...style, fontWeight: "bold" };
      else if (c === 2) style = { ...style, opacity: 0.7 };
      else if (c === 22) { const { fontWeight, opacity, ...r } = style; style = r; } // eslint-disable-line no-unused-vars
      else if (c === 39) { const { color, ...r } = style; style = r; } // eslint-disable-line no-unused-vars
      else if (FG[c]) style = { ...style, color: FG[c] };
      // 40-49 (bg) and others are ignored
    }
  }
  push(text.slice(last));
  return out;
}
