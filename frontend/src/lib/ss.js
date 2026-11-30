import { useCallback } from "react";
import { useApi } from "contexts/AuthContext";
import { dateLocale } from "i18n";

// useCall(): returns call(action, payload) bound to the encrypted session, with
// session-loss handling (via useApi). Every ShadowSpray page talks to the
// backend through this.
export function useCall() {
  const api = useApi();
  return useCallback((action, payload) => api((c) => c.call(action, payload)), [api]);
}

// Status -> tailwind color token, shared by job/campaign badges.
export const STATUS_COLOR = {
  pending: "text-yellow-500 bg-yellow-500/10 border-yellow-500/30",
  running: "text-blue-500 bg-blue-500/10 border-blue-500/30",
  completed: "text-green-500 bg-green-500/10 border-green-500/30",
  failed: "text-red-500 bg-red-500/10 border-red-500/30",
  cancelled: "text-gray-400 bg-gray-500/10 border-gray-500/30",
  draft: "text-gray-400 bg-gray-500/10 border-gray-500/30",
  preparing: "text-cyan-500 bg-cyan-500/10 border-cyan-500/30",
  paused: "text-orange-500 bg-orange-500/10 border-orange-500/30",
  healthy: "text-green-500 bg-green-500/10 border-green-500/30",
  unreachable: "text-red-500 bg-red-500/10 border-red-500/30",
  unknown: "text-gray-400 bg-gray-500/10 border-gray-500/30",
};

// downloadBase64 turns a base64 payload (e.g. an .xlsx export returned over the
// encrypted channel) into a browser download.
export function downloadBase64(b64, filename, contentType) {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  const blob = new Blob([bytes], { type: contentType || "application/octet-stream" });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

export function fmtDate(epochOrIso) {
  if (!epochOrIso) return "—";
  const d = typeof epochOrIso === "number" ? new Date(epochOrIso * 1000) : new Date(epochOrIso);
  if (isNaN(d.getTime())) return "—";
  return d.toLocaleString(dateLocale());
}
