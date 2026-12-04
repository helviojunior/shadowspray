import { useState, useEffect, useRef } from "react";
import { Link, Outlet, useLocation, useNavigate } from "react-router-dom";
import { createPortal } from "react-dom";
import {
  LayoutDashboard, Rocket, KeyRound, FileText, Settings, Radio, Building2,
  ChevronDown, ChevronLeft, ChevronRight, Moon, Sun, LogOut, Languages,
  AlertTriangle, RefreshCw, X, Eye, EyeOff,
} from "lucide-react";
import Logo from "components/brand/Logo";
import { useSecrets } from "contexts/SecretsContext";
import { cn } from "lib/utils";
import { useAuth } from "contexts/AuthContext";
import { useUiSettings } from "contexts/UiSettingsContext";
import { useConnectionStatus } from "contexts/ConnectionStatusContext";
import { useI18n, LANGUAGE_OPTIONS } from "i18n";
import { Button } from "components/ui/button";
import ConnectionBridge from "components/ConnectionBridge";
import { APP_VERSION } from "version";

const APP_OWNER = "M4v3r1ck";
const APP_YEAR = 2026;

// Multi-level menu (accordion groups), same shape as shadowindex. Labels are
// resolved through i18n via labelKey (nav.*).
const menuStructure = [
  { id: "dashboard", path: "/", icon: LayoutDashboard, labelKey: "nav.dashboard", children: null },
  { id: "clients", path: "/clients", icon: Building2, labelKey: "nav.clients", children: null },
  { id: "operacao", icon: Rocket, labelKey: "nav.operation", children: [
    { id: "campaigns", path: "/campaigns", labelKey: "nav.campaigns" },
    { id: "jobs", path: "/jobs", labelKey: "nav.jobs" },
  ]},
  { id: "resultados", icon: KeyRound, labelKey: "nav.results", children: [
    { id: "credentials", path: "/credentials", labelKey: "nav.credentials" },
    { id: "attempts", path: "/attempts", labelKey: "nav.attempts" },
    { id: "emails", path: "/emails", labelKey: "nav.emails" },
    { id: "tenants", path: "/tenants", labelKey: "nav.tenants" },
  ]},
  { id: "recursos", icon: FileText, labelKey: "nav.resources", children: [
    { id: "wordlists", path: "/resources/wordlists", labelKey: "nav.wordlists" },
  ]},
  { id: "config", icon: Settings, labelKey: "nav.config", children: [
    { id: "settings", path: "/settings", labelKey: "nav.settings" },
    { id: "docker", path: "/hosts", labelKey: "nav.docker" },
    { id: "pools", path: "/pools", labelKey: "nav.pools" },
    { id: "webhooks", path: "/webhooks", labelKey: "nav.webhooks" },
  ]},
  { id: "auditoria", icon: Radio, labelKey: "nav.audit", children: [
    { id: "console", path: "/console", labelKey: "nav.console" },
    { id: "logs", path: "/logs", labelKey: "nav.logs" },
    { id: "utilization", path: "/utilization", labelKey: "nav.utilization" },
    { id: "audit", path: "/audit", labelKey: "nav.externalCalls" },
  ]},
];

const colorWithAlpha = (hex, alpha) => {
  const m = /^#([0-9a-f]{6})$/i.exec(hex || "");
  if (!m) return hex;
  const int = parseInt(m[1], 16);
  return `rgba(${(int >> 16) & 255}, ${(int >> 8) & 255}, ${int & 255}, ${alpha})`;
};

const findActiveMenu = (pathname) => {
  for (const menu of menuStructure) {
    if (menu.path === pathname || (menu.path && menu.path !== "/" && pathname.startsWith(menu.path + "/"))) {
      return { menuId: menu.id, subMenuId: null };
    }
    if (menu.children) {
      const sorted = [...menu.children].sort((a, b) => b.path.length - a.path.length);
      for (const child of sorted) {
        if (pathname === child.path || pathname.startsWith(child.path + "/")) {
          return { menuId: menu.id, subMenuId: child.id };
        }
      }
    }
  }
  return { menuId: "dashboard", subMenuId: null };
};

// ThemeToggle & LanguageSelect are reused by the login screen.
export function ThemeToggle({ darkMode, setDarkMode }) {
  return (
    <Button variant="ghost" size="icon" onClick={() => setDarkMode(!darkMode)} className="rounded-full" aria-label="Tema">
      {darkMode ? <Sun size={20} /> : <Moon size={20} />}
    </Button>
  );
}

// SecretsToggle flips the global show/hide-passwords preference (persisted,
// applied on-the-fly everywhere). Eye = passwords visible, EyeOff = hidden.
export function SecretsToggle() {
  const { show, toggle } = useSecrets();
  const { t } = useI18n();
  const label = show ? t("common.hidePasswords") : t("common.showPasswords");
  return (
    <Button variant="ghost" size="icon" onClick={toggle} className="rounded-full" aria-label={label} title={label}>
      {show ? <Eye size={20} /> : <EyeOff size={20} />}
    </Button>
  );
}

// Language switcher: mirrors shadowindex's LanguageSwitcher (Languages icon +
// flag + CODE trigger, with a flag + full-name dropdown). Portal-rendered so it
// is never clipped, closes on outside click / Escape.
export function LanguageSelect() {
  const { lang, setLanguage, t } = useI18n();
  const [pos, setPos] = useState(null);
  const btn = useRef(null);
  const panel = useRef(null);
  const active = LANGUAGE_OPTIONS.find((o) => o.value === lang) || LANGUAGE_OPTIONS[0];

  useEffect(() => {
    if (!pos) return undefined;
    const close = (e) => {
      if (panel.current?.contains(e.target) || btn.current?.contains(e.target)) return;
      setPos(null);
    };
    const esc = (e) => e.key === "Escape" && setPos(null);
    window.addEventListener("mousedown", close);
    window.addEventListener("keydown", esc);
    return () => {
      window.removeEventListener("mousedown", close);
      window.removeEventListener("keydown", esc);
    };
  }, [pos]);

  const toggle = () => {
    if (pos) return setPos(null);
    const r = btn.current.getBoundingClientRect();
    setPos({ top: r.bottom + 6, right: window.innerWidth - r.right });
  };

  return (
    <>
      <Button
        ref={btn}
        variant="ghost"
        size="sm"
        className="gap-1.5 px-2"
        title={t("common.language", "Language")}
        aria-haspopup="menu"
        aria-expanded={!!pos}
        onClick={toggle}
      >
        <Languages className="h-4 w-4" />
        <span className="text-sm">{active.flag} {active.code}</span>
      </Button>
      {pos &&
        createPortal(
          <div
            ref={panel}
            role="menu"
            className="fixed z-[90] min-w-40 rounded-lg border border-border bg-card p-1 shadow-xl animate-fade-in"
            style={{ top: pos.top, right: pos.right }}
          >
            {LANGUAGE_OPTIONS.map((o) => (
              <button
                key={o.value}
                type="button"
                role="menuitem"
                onClick={() => { setLanguage(o.value); setPos(null); }}
                className={cn(
                  "flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-sm hover:bg-muted",
                  o.value === lang && "font-semibold"
                )}
              >
                <span>{o.flag}</span>
                {o.label}
              </button>
            ))}
          </div>,
          document.body
        )}
    </>
  );
}

// Red keepalive banner shown when the backend stops responding (mirrors
// shadowindex). Retry re-probes /healthz; the X dismisses until the next drop.
function ConnectionBanner() {
  const { isConnected, errorKey, resetConnection } = useConnectionStatus();
  const { t } = useI18n();
  const [retrying, setRetrying] = useState(false);
  if (isConnected) return null;

  const retry = async () => {
    setRetrying(true);
    try {
      const res = await fetch("/healthz", { method: "GET", cache: "no-store" });
      if (res.ok) resetConnection();
    } catch { /* still down */ }
    finally { setRetrying(false); }
  };

  return (
    <div
      className="flex items-center justify-between px-4 py-2 bg-red-500/70 text-white z-[60] animate-in"
      role="alert"
    >
      <div className="flex items-center gap-3">
        <AlertTriangle className="h-5 w-5 flex-shrink-0" />
        <span className="text-sm font-medium">{t(errorKey || "connection.failed")}</span>
      </div>
      <div className="flex items-center gap-2">
        <Button variant="ghost" size="sm" onClick={retry} disabled={retrying} className="h-7 px-3 text-white hover:bg-white/20">
          <RefreshCw className={cn("mr-1.5 h-4 w-4", retrying && "animate-spin")} />
          {retrying ? t("connection.trying") : t("connection.tryAgain")}
        </Button>
        <Button variant="ghost" size="icon" onClick={resetConnection} aria-label={t("connection.dismiss")} className="h-7 w-7 text-white hover:bg-white/20">
          <X className="h-4 w-4" />
        </Button>
      </div>
    </div>
  );
}

export default function AppLayout({ darkMode, setDarkMode }) {
  const [sidebarCollapsed, setSidebarCollapsed] = useState(() => {
    try { return localStorage.getItem("sidebarCollapsed") === "true"; } catch { return false; }
  });
  const [expandedMenus, setExpandedMenus] = useState({});
  const [hoveredMenu, setHoveredMenu] = useState(null);
  const [flyoutPosition, setFlyoutPosition] = useState({ top: 0 });
  const [isSmallScreen, setIsSmallScreen] = useState(false);
  const hoverTimeoutRef = useRef(null);
  const location = useLocation();
  const navigate = useNavigate();
  const { user, logout } = useAuth();
  const { t } = useI18n();
  const { sidebarActiveColor: activeColor, logoUrl, logoAlign } = useUiSettings();

  const { menuId: activeMenuId, subMenuId: activeSubMenuId } = findActiveMenu(location.pathname);

  useEffect(() => {
    if (!sidebarCollapsed && activeMenuId) setExpandedMenus({ [activeMenuId]: true });
  }, [activeMenuId, sidebarCollapsed]);

  useEffect(() => {
    const check = () => setIsSmallScreen(window.innerWidth < 1024);
    check();
    window.addEventListener("resize", check);
    return () => window.removeEventListener("resize", check);
  }, []);

  useEffect(() => {
    try { localStorage.setItem("sidebarCollapsed", sidebarCollapsed); } catch { /* ignore */ }
  }, [sidebarCollapsed]);

  useEffect(() => { if (!sidebarCollapsed) setHoveredMenu(null); }, [sidebarCollapsed]);

  const effectiveCollapsed = isSmallScreen || sidebarCollapsed;

  const toggleMenu = (menuId) => {
    if (!effectiveCollapsed) setExpandedMenus((p) => ({ ...p, [menuId]: !p[menuId] }));
  };
  const handleMenuHover = (menuId, event) => {
    if (effectiveCollapsed) {
      clearTimeout(hoverTimeoutRef.current);
      setHoveredMenu(menuId);
      if (event?.currentTarget) setFlyoutPosition({ top: event.currentTarget.getBoundingClientRect().top });
    }
  };
  const handleMenuLeave = () => {
    if (effectiveCollapsed) hoverTimeoutRef.current = setTimeout(() => setHoveredMenu(null), 150);
  };

  const doLogout = async () => { await logout(); navigate("/login", { replace: true }); };

  const renderMenuItem = (item) => {
    const Icon = item.icon;
    const hasChildren = item.children && item.children.length > 0;
    const isExpanded = expandedMenus[item.id];
    const isActive = item.id === activeMenuId;
    const isHovered = hoveredMenu === item.id;

    if (!hasChildren) {
      const content = (
        <Link
          to={item.path}
          title={effectiveCollapsed ? t(item.labelKey) : undefined}
          style={isActive ? { color: activeColor } : undefined}
          className={cn(
            "flex items-center transition-all text-sm relative",
            effectiveCollapsed ? "justify-center p-2.5" : "justify-start gap-3 px-4 py-2.5",
            isActive ? "font-medium" : "text-muted-foreground hover:text-foreground hover:bg-muted/30"
          )}
        >
          <Icon size={18} />
          {!effectiveCollapsed && <span className="font-medium text-sm">{t(item.labelKey)}</span>}
        </Link>
      );
      return <div key={item.id}>{content}</div>;
    }

    return (
      <div key={item.id} className="relative" onMouseEnter={(e) => handleMenuHover(item.id, e)} onMouseLeave={handleMenuLeave}>
        <button
          onClick={() => toggleMenu(item.id)}
          className={cn(
            "w-full flex items-center transition-all text-sm",
            effectiveCollapsed ? "justify-center p-2.5" : "justify-between px-4 py-2.5",
            isActive ? "text-foreground" : "text-muted-foreground hover:text-foreground hover:bg-muted/30"
          )}
        >
          <div className="flex items-center gap-3">
            <Icon size={18} />
            {!effectiveCollapsed && <span className="font-medium text-sm">{t(item.labelKey)}</span>}
          </div>
          {!effectiveCollapsed && <ChevronDown size={16} className={cn("transition-transform duration-200", isExpanded ? "rotate-180" : "")} />}
        </button>

        {effectiveCollapsed && isHovered && createPortal(
          <div
            className="fixed min-w-[180px]"
            style={{ left: "72px", top: `${flyoutPosition.top}px`, zIndex: 99999 }}
            onMouseEnter={(e) => handleMenuHover(item.id, e)}
            onMouseLeave={handleMenuLeave}
          >
            <div className="absolute left-0 top-3 -ml-1.5 w-3 h-3 bg-popover border-l border-t border-border rotate-[-45deg]" style={{ zIndex: 99999 }} />
            <div className="bg-popover border border-border rounded-lg shadow-2xl py-2 ml-1">
              <div className="px-3 py-2 border-b border-border"><span className="font-semibold text-sm">{t(item.labelKey)}</span></div>
              {item.children.map((child) => {
                const childActive = child.id === activeSubMenuId;
                return (
                  <Link
                    key={child.id}
                    to={child.path}
                    style={childActive ? { color: activeColor, backgroundColor: colorWithAlpha(activeColor, 0.1) } : undefined}
                    className={cn("block px-4 py-2 text-sm transition-colors", childActive ? "font-medium" : "text-muted-foreground hover:bg-muted hover:text-foreground")}
                    onClick={() => setHoveredMenu(null)}
                  >
                    {t(child.labelKey)}
                  </Link>
                );
              })}
            </div>
          </div>,
          document.body
        )}

        {!effectiveCollapsed && isExpanded && (
          <div className="space-y-0.5 bg-black/20">
            {item.children.map((child) => {
              const childActive = child.id === activeSubMenuId;
              return (
                <Link
                  key={child.id}
                  to={child.path}
                  style={childActive ? { color: activeColor } : undefined}
                  className={cn("block w-full pl-11 pr-4 py-2 text-sm transition-colors", childActive ? "font-medium" : "text-muted-foreground/70 hover:text-foreground hover:bg-white/5")}
                >
                  {t(child.labelKey)}
                </Link>
              );
            })}
          </div>
        )}
      </div>
    );
  };

  return (
    <ConnectionBridge>
    <div className="flex flex-col h-screen overflow-hidden bg-background">
      <ConnectionBanner />
      {/* Top header - full width */}
      <header className="flex items-center justify-between bg-card border-b border-border z-50">
        <div className={cn(
          "flex items-center gap-2 px-4 py-3 border-r border-border w-52",
          logoAlign === "center" ? "justify-center" : logoAlign === "right" ? "justify-end" : "justify-start"
        )}>
          {logoUrl ? (
            <img src={logoUrl} alt="Logo" className="h-7 w-auto max-w-full object-contain" />
          ) : (
            <Logo className="h-7 w-auto max-w-full object-contain" />
          )}
        </div>
        <div className="flex items-center gap-3 flex-1 justify-end px-6 py-3">
          <div className="h-6 w-px bg-border" />
          <LanguageSelect />
          <div className="h-6 w-px bg-border" />
          <SecretsToggle />
          <div className="h-6 w-px bg-border" />
          <ThemeToggle darkMode={darkMode} setDarkMode={setDarkMode} />
          <div className="h-6 w-px bg-border" />
          {user && <><span className="hidden text-sm text-muted-foreground sm:inline">{user.username}</span><div className="hidden h-6 w-px bg-border sm:block" /></>}
          <Button size="sm" variant="ghost" onClick={doLogout}><LogOut className="h-4 w-4" /> {t("nav.signOut")}</Button>
        </div>
      </header>

      {/* Sidebar + content */}
      <div className="flex flex-1 overflow-hidden">
        <aside className={cn("relative bg-card border-r border-border transition-all duration-300 ease-in-out flex-shrink-0", effectiveCollapsed ? "w-16" : "w-52")}>
          <div className="flex flex-col h-full">
            <nav className={cn("flex-1 space-y-0.5 overflow-y-auto scrollbar-thin pt-2", effectiveCollapsed ? "px-2" : "px-0")}>
              {menuStructure.map(renderMenuItem)}
            </nav>
            <div className={cn("border-t border-border transition-all duration-300 flex items-end relative", isSmallScreen ? "hidden" : "flex", effectiveCollapsed ? "p-2 justify-center min-h-[60px]" : "p-3 justify-between min-h-[70px]")}>
              {!effectiveCollapsed && (
                <div className="text-xs text-muted-foreground">
                  <div className="text-[11px] font-medium">ShadowSpray v{APP_VERSION}</div>
                  <div className="text-[10px] text-muted-foreground/60">© {APP_OWNER} {APP_YEAR}</div>
                </div>
              )}
              <button
                onClick={() => setSidebarCollapsed(!sidebarCollapsed)}
                className={cn(
                  "flex items-center justify-center transition-all duration-200",
                  effectiveCollapsed
                    ? "w-10 h-10 rounded-full bg-primary/10 hover:bg-primary/20 text-primary border border-primary/30 hover:border-primary/50 shadow-sm"
                    : "absolute right-0 bottom-[10px] w-[35px] h-[45px] rounded-l-lg bg-muted/50 hover:bg-muted text-muted-foreground hover:text-foreground"
                )}
              >
                {effectiveCollapsed ? <ChevronRight size={18} /> : <ChevronLeft size={20} />}
              </button>
            </div>
          </div>
        </aside>

        <main className="flex-1 overflow-y-auto p-6 bg-background relative">
          <Outlet />
        </main>
      </div>
    </div>
    </ConnectionBridge>
  );
}
