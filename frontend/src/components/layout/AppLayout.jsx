import { useState } from "react";
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { useAuth } from "contexts/AuthContext";
import { useI18n, LANGUAGE_OPTIONS } from "i18n";
import { cn } from "lib/utils";
import { Button } from "components/ui/button";
import {
  LayoutDashboard, Rocket, ListTodo, Terminal, KeyRound, Target, Building2,
  Server, Network, Radio, Webhook, Settings, Moon, Sun, LogOut, ShieldAlert, Menu,
  FileText, Activity,
} from "lucide-react";

const NAV = [
  { section: "Operação", items: [
    { to: "/", label: "Dashboard", icon: LayoutDashboard, end: true },
    { to: "/campaigns", label: "Campanhas", icon: Rocket },
    { to: "/jobs", label: "Jobs", icon: ListTodo },
    { to: "/console", label: "Console", icon: Terminal },
  ]},
  { section: "Resultados", items: [
    { to: "/credentials", label: "Credenciais", icon: KeyRound },
    { to: "/attempts", label: "Tentativas", icon: Target },
    { to: "/tenants", label: "Tenant O365", icon: Building2 },
    { to: "/utilization", label: "Utilização", icon: Activity },
  ]},
  { section: "Recursos", items: [
    { to: "/resources/wordlists", label: "Wordlists", icon: FileText },
  ]},
  { section: "Infraestrutura", items: [
    { to: "/hosts", label: "Docker Hosts", icon: Server },
    { to: "/pools", label: "Spray Pools", icon: Network },
  ]},
  { section: "Integrações", items: [
    { to: "/audit", label: "Auditoria", icon: Radio },
    { to: "/webhooks", label: "Webhooks", icon: Webhook },
    { to: "/settings", label: "Configurações", icon: Settings },
  ]},
];

// ThemeToggle: a sun/moon button. Reused by the login screen and the top bar.
export function ThemeToggle({ darkMode, setDarkMode }) {
  return (
    <button
      className="rounded-md p-2 text-muted-foreground hover:bg-accent hover:text-foreground"
      onClick={() => setDarkMode((v) => !v)}
      aria-label="Tema"
    >
      {darkMode ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
    </button>
  );
}

// LanguageSelect: EN / PT-BR switch, reused by the login screen.
export function LanguageSelect() {
  const { lang, setLanguage } = useI18n();
  return (
    <select
      className="h-9 rounded-md border border-input bg-background px-2 text-sm"
      value={lang}
      onChange={(e) => setLanguage(e.target.value)}
      aria-label="Language"
    >
      {LANGUAGE_OPTIONS.map((o) => (
        <option key={o.value} value={o.value}>{o.label}</option>
      ))}
    </select>
  );
}

function Sidebar({ onNavigate }) {
  return (
    <nav className="flex h-full flex-col gap-6 overflow-y-auto p-4">
      <div className="flex items-center gap-2 px-2 py-1">
        <ShieldAlert className="h-6 w-6 text-primary" />
        <span className="text-lg font-bold tracking-tight">ShadowSpray</span>
      </div>
      {NAV.map((group) => (
        <div key={group.section} className="space-y-1">
          <div className="px-2 text-xs font-semibold uppercase tracking-wider text-muted-foreground">
            {group.section}
          </div>
          {group.items.map((it) => (
            <NavLink
              key={it.to}
              to={it.to}
              end={it.end}
              onClick={onNavigate}
              className={({ isActive }) =>
                cn(
                  "flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium transition-colors",
                  isActive
                    ? "bg-primary/15 text-primary"
                    : "text-foreground/70 hover:bg-accent hover:text-foreground"
                )
              }
            >
              <it.icon className="h-4 w-4 shrink-0" />
              {it.label}
            </NavLink>
          ))}
        </div>
      ))}
    </nav>
  );
}

export default function AppLayout({ darkMode, setDarkMode }) {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const [mobileOpen, setMobileOpen] = useState(false);

  const doLogout = async () => {
    await logout();
    navigate("/login", { replace: true });
  };

  return (
    <div className="flex h-screen w-full bg-background text-foreground">
      {/* Desktop sidebar */}
      <aside className="hidden w-64 shrink-0 border-r border-border bg-card md:block">
        <Sidebar />
      </aside>

      {/* Mobile drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-50 md:hidden" onClick={() => setMobileOpen(false)}>
          <div className="absolute inset-0 bg-black/50" />
          <aside className="absolute left-0 top-0 h-full w-64 border-r border-border bg-card" onClick={(e) => e.stopPropagation()}>
            <Sidebar onNavigate={() => setMobileOpen(false)} />
          </aside>
        </div>
      )}

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 shrink-0 items-center justify-between gap-4 border-b border-border bg-card px-4">
          <button className="rounded-md p-2 hover:bg-accent md:hidden" onClick={() => setMobileOpen(true)} aria-label="Menu">
            <Menu className="h-5 w-5" />
          </button>
          <div className="flex-1" />
          <div className="flex items-center gap-2">
            <ThemeToggle darkMode={darkMode} setDarkMode={setDarkMode} />
            {user && (
              <span className="hidden text-sm text-muted-foreground sm:inline">{user.username}</span>
            )}
            <Button size="sm" variant="ghost" onClick={doLogout}>
              <LogOut className="h-4 w-4" /> Sair
            </Button>
          </div>
        </header>
        <main className="min-h-0 flex-1 overflow-y-auto p-6">
          <Outlet />
        </main>
      </div>
    </div>
  );
}
