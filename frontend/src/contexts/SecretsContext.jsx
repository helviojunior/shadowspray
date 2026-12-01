import { createContext, useContext, useCallback, useEffect, useState } from "react";

// Global "show / hide passwords" preference. Default is SHOW. Persisted in the
// browser like the language choice (localStorage), and applied on-the-fly across
// every screen through this context.
const Ctx = createContext(null);
const KEY = "shadowspray.showSecrets";
const MASK = "••••••••";

export function SecretsProvider({ children }) {
  const [show, setShow] = useState(() => {
    try {
      const v = localStorage.getItem(KEY);
      return v === null ? true : v === "1"; // default: show
    } catch {
      return true;
    }
  });
  useEffect(() => {
    try { localStorage.setItem(KEY, show ? "1" : "0"); } catch { /* ignore */ }
  }, [show]);
  const toggle = useCallback(() => setShow((s) => !s), []);
  return <Ctx.Provider value={{ show, toggle }}>{children}</Ctx.Provider>;
}

export function useSecrets() {
  return useContext(Ctx) || { show: true, toggle: () => {} };
}

// Secret renders a password/secret value, masked with a fixed-width placeholder
// (so the real length never leaks) while hiding is on. Empty -> em dash.
export function Secret({ value }) {
  const { show } = useSecrets();
  if (value == null || value === "") return "—";
  return show ? value : MASK;
}

// maskSecretsIn replaces every occurrence of secret in text with the mask (used
// for free-text like console logs that embed the password). No-op when showing.
export function maskSecretsIn(text, secret, show) {
  if (show || !text || !secret) return text;
  return text.split(secret).join(MASK);
}
