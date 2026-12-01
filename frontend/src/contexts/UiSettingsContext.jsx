import { createContext, useContext, useState, useEffect, useCallback } from "react";
import { useAuth } from "contexts/AuthContext";
import { useCall } from "lib/ss";

// Branding/appearance settings (logo, favicon, logo alignment, sidebar active
// color), loaded from the backend once the user is authenticated.
const Ctx = createContext(null);
const DEFAULTS = { logoUrl: "", faviconUrl: "", logoAlign: "center", sidebarActiveColor: "#34d399" };

export function UiSettingsProvider({ children }) {
  const { user } = useAuth();
  const call = useCall();
  const [ui, setUi] = useState(DEFAULTS);

  const refresh = useCallback(async () => {
    try {
      const r = await call("branding_get");
      setUi({
        logoUrl: r.logo_url || "",
        faviconUrl: r.favicon_url || "",
        logoAlign: r.logo_align || "center",
        sidebarActiveColor: r.sidebar_active_color || "#34d399",
      });
    } catch {
      /* not authed yet / unavailable: keep defaults */
    }
  }, [call]);

  useEffect(() => { if (user) refresh(); }, [user, refresh]);

  useEffect(() => {
    if (!ui.faviconUrl) return;
    let link = document.querySelector("link[rel~='icon']");
    if (!link) { link = document.createElement("link"); link.rel = "icon"; document.head.appendChild(link); }
    link.href = ui.faviconUrl;
  }, [ui.faviconUrl]);

  return <Ctx.Provider value={{ ...ui, refresh }}>{children}</Ctx.Provider>;
}

export function useUiSettings() {
  return useContext(Ctx) || { ...DEFAULTS, refresh: () => {} };
}
