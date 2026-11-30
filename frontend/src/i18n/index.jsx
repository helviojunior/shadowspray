import { createContext, useContext, useState, useCallback, useEffect } from "react";
import { LOCALES } from "./locales";

// Per-page translation namespaces live in ./locales/<lng>/<ns>.json and are
// loaded automatically (Vite import.meta.glob). A file locales/en/campaigns.json
// with { "title": "Campaigns" } contributes the flat key "campaigns.title".
// Nested objects are flattened with dots. These are merged ON TOP of the base
// LOCALES map (which still holds the shared login/account/common keys), so new
// pages can add their own namespace file without touching a shared catalog.
const NS_MODULES = import.meta.glob("./locales/*/*.json", { eager: true });

function flattenInto(obj, prefix, out) {
  for (const [k, v] of Object.entries(obj)) {
    const key = prefix ? `${prefix}.${k}` : k;
    if (v && typeof v === "object" && !Array.isArray(v)) flattenInto(v, key, out);
    else out[key] = v;
  }
  return out;
}

function buildCatalogs() {
  const cat = {};
  for (const lng of Object.keys(LOCALES)) cat[lng] = { ...LOCALES[lng] };
  for (const [path, mod] of Object.entries(NS_MODULES)) {
    const m = path.match(/\/locales\/([^/]+)\/([^/]+)\.json$/);
    if (!m) continue;
    const [, lng, ns] = m;
    if (!cat[lng]) cat[lng] = {};
    flattenInto(mod.default || mod, ns, cat[lng]);
  }
  return cat;
}

const CATALOGS = buildCatalogs();

export const SUPPORTED = ["en", "pt-br"];
export const FALLBACK = "en";
const STORAGE_KEY = "shadowspray.lang";

// Visual metadata for the language switcher (mirrors shadowindex: flag + code).
export const LANGUAGE_OPTIONS = [
  { value: "en", code: "EN", label: "English", flag: "🇺🇸" },
  { value: "pt-br", code: "PT", label: "Português", flag: "🇧🇷" },
];

// EN is the default language and the fallback of every translation. The
// browser language is tried first; anything unsupported falls back to EN.
export function normalize(lang) {
  const value = (lang || "").trim().toLowerCase().replace("_", "-");
  if (SUPPORTED.includes(value)) return value;
  const base = value.split("-")[0];
  if (base === "pt") return "pt-br";
  if (base === "en") return "en";
  return null;
}

export function detectBrowserLanguage() {
  const candidates =
    navigator.languages && navigator.languages.length ? navigator.languages : [navigator.language];
  for (const c of candidates) {
    const n = normalize(c);
    if (n) return n;
  }
  return FALLBACK;
}

function initialLanguage() {
  try {
    const saved = normalize(localStorage.getItem(STORAGE_KEY));
    if (saved) return saved;
  } catch {
    /* storage unavailable */
  }
  return detectBrowserLanguage();
}

// Active language mirror for non-React consumers (e.g. date formatting). Kept in
// sync with the provider so dates render in the user's selected locale.
let activeLang = FALLBACK;
try { activeLang = initialLanguage(); } catch { /* ssr/no storage */ }

// BCP-47 locale for the active app language, used to format dates/numbers.
export function dateLocale() {
  return activeLang === "pt-br" ? "pt-BR" : "en-US";
}

const I18nContext = createContext(null);

export function I18nProvider({ children }) {
  const [lang, setLang] = useState(initialLanguage);
  activeLang = lang;

  const setLanguage = useCallback((value) => {
    const next = normalize(value) || FALLBACK;
    activeLang = next;
    setLang(next);
    try {
      localStorage.setItem(STORAGE_KEY, next);
    } catch {
      /* ignore */
    }
  }, []);

  useEffect(() => {
    document.documentElement.setAttribute("lang", lang);
  }, [lang]);

  const t = useCallback(
    (key, fallbackText) => {
      const table = CATALOGS[lang] || CATALOGS[FALLBACK];
      return table[key] ?? CATALOGS[FALLBACK][key] ?? fallbackText ?? key;
    },
    [lang]
  );

  // Simple interpolation: tf("x.y", { n: 1 }) replaces {n}.
  const tf = useCallback(
    (key, params = {}, fallbackText) => {
      const text = t(key, fallbackText);
      return Object.keys(params).reduce((acc, k) => acc.replaceAll(`{${k}}`, params[k]), text);
    },
    [t]
  );

  return (
    <I18nContext.Provider value={{ lang, setLanguage, t, tf }}>{children}</I18nContext.Provider>
  );
}

export function useI18n() {
  const ctx = useContext(I18nContext);
  if (!ctx) throw new Error("useI18n must be used within I18nProvider");
  return ctx;
}
