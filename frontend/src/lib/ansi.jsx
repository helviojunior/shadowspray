// Minimal ANSI SGR -> React spans converter, for the live Docker console.
// Handles reset, bold/dim, 16-color foregrounds AND 256-color / truecolor
// (38;5;N and 38;2;r;g;b) — the forms TrevorSpray emits (e.g. [1;38;5;118m).
// Background codes are consumed but not applied; unsupported codes are ignored.

const FG = {
  30: "#3f3f46", 31: "#ef4444", 32: "#22c55e", 33: "#eab308",
  34: "#3b82f6", 35: "#d946ef", 36: "#06b6d4", 37: "#d4d4d4",
  90: "#6b7280", 91: "#f87171", 92: "#4ade80", 93: "#facc15",
  94: "#60a5fa", 95: "#e879f9", 96: "#22d3ee", 97: "#ffffff",
};

// Standard xterm 16-color palette (indices 0-15) for 256-color codes 0-15.
const ANSI16 = [
  "#000000", "#cd0000", "#00cd00", "#cdcd00", "#0000ee", "#cd00cd", "#00cdcd", "#e5e5e5",
  "#7f7f7f", "#ff0000", "#00ff00", "#ffff00", "#5c5cff", "#ff00ff", "#00ffff", "#ffffff",
];

// xterm256 maps a 256-color index to a hex color (16 base + 6x6x6 cube + grays).
function xterm256(n) {
  if (n < 16) return ANSI16[n] || null;
  if (n >= 232) { const v = 8 + (n - 232) * 10; return rgbHex(v, v, v); }
  const i = n - 16, levels = [0, 95, 135, 175, 215, 255];
  return rgbHex(levels[Math.floor(i / 36) % 6], levels[Math.floor(i / 6) % 6], levels[i % 6]);
}
const rgbHex = (r, g, b) => "#" + [r, g, b].map((x) => Math.max(0, Math.min(255, x)).toString(16).padStart(2, "0")).join("");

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
  // Drop any stray carriage returns. In-place progress redraws (e.g.
  // TrevorSpray "Enumerated N / M accounts\r") are already split into separate
  // log rows at ingestion (orchestrator sink), so each line carries its own
  // instance prefix; this only guards old rows / partial chunks. Splitting \r
  // into a newline HERE must be avoided — it would add lines inside a single
  // prefixed row and strip the instance origin from everything after the first.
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
    for (let i = 0; i < codes.length; i++) {
      const c = codes[i];
      if (c === 0) style = {};
      else if (c === 1) style = { ...style, fontWeight: "bold" };
      else if (c === 2) style = { ...style, opacity: 0.7 };
      else if (c === 22) { const { fontWeight, opacity, ...r } = style; style = r; } // eslint-disable-line no-unused-vars
      else if (c === 39) { const { color, ...r } = style; style = r; } // eslint-disable-line no-unused-vars
      else if (c === 38) {
        // 38;5;N (256-color) or 38;2;r;g;b (truecolor)
        if (codes[i + 1] === 5) { const col = xterm256(codes[i + 2]); if (col) style = { ...style, color: col }; i += 2; }
        else if (codes[i + 1] === 2) { style = { ...style, color: rgbHex(codes[i + 2], codes[i + 3], codes[i + 4]) }; i += 4; }
      }
      else if (c === 48) { // background: consume params, do not apply
        if (codes[i + 1] === 5) i += 2; else if (codes[i + 1] === 2) i += 4;
      }
      else if (FG[c]) style = { ...style, color: FG[c] };
      // other codes (plain bg 40-47, etc.) are ignored
    }
  }
  push(text.slice(last));
  return out;
}
