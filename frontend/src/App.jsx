import { createContext, useContext, useEffect, useState } from "react";
import { createBrowserRouter, Navigate, Outlet, RouterProvider } from "react-router-dom";
import { Loader2 } from "lucide-react";
import { AuthProvider, useAuth } from "contexts/AuthContext";
import { DialogProvider } from "contexts/DialogContext";
import { ToastProvider } from "contexts/ToastContext";
import { UiSettingsProvider } from "contexts/UiSettingsContext";
import { SecretsProvider } from "contexts/SecretsContext";
import { ConnectionStatusProvider } from "contexts/ConnectionStatusContext";
import { I18nProvider } from "i18n";
import AppLayout from "components/layout/AppLayout";
import Login from "pages/Login";
import Account from "pages/Account";
import Dashboard from "pages/Dashboard";
import Clients from "pages/Clients";
import ClientForm from "pages/ClientForm";
import ClientDetail from "pages/ClientDetail";
import Campaigns from "pages/Campaigns";
import CampaignNew from "pages/CampaignNew";
import CampaignDetail from "pages/CampaignDetail";
import Jobs from "pages/Jobs";
import JobDetail from "pages/JobDetail";
import Console from "pages/Console";
import Credentials from "pages/Credentials";
import Attempts from "pages/Attempts";
import Emails from "pages/Emails";
import Tenants from "pages/Tenants";
import Utilization from "pages/Utilization";
import LogsView from "pages/LogsView";
import InstanceLog from "pages/InstanceLog";
import Wordlists from "pages/Wordlists";
import WordlistEdit from "pages/WordlistEdit";
import Hosts from "pages/Hosts";
import HostNew from "pages/HostNew";
import HostDetail from "pages/HostDetail";
import Pools from "pages/Pools";
import PoolNew from "pages/PoolNew";
import Audit from "pages/Audit";
import Webhooks from "pages/Webhooks";
import WebhookNew from "pages/WebhookNew";
import SettingsPage from "pages/Settings";

const THEME_KEY = "shadowspray.theme";
const ThemeContext = createContext({ darkMode: true, setDarkMode: () => {} });

function initialDark() {
  try {
    const v = localStorage.getItem(THEME_KEY);
    if (v) return v === "dark";
  } catch { /* storage unavailable */ }
  return true;
}

function Root() {
  return (
    <I18nProvider>
      <ToastProvider>
        <AuthProvider>
          <DialogProvider>
            <UiSettingsProvider>
              <SecretsProvider>
                <ConnectionStatusProvider>
                  <Outlet />
                </ConnectionStatusProvider>
              </SecretsProvider>
            </UiSettingsProvider>
          </DialogProvider>
        </AuthProvider>
      </ToastProvider>
    </I18nProvider>
  );
}

function LoginRoute() {
  return <Login {...useContext(ThemeContext)} />;
}

// Protected layout: requires an authenticated session.
function LayoutRoute() {
  const { user, status } = useAuth();
  if (!user) {
    if (status === "connecting") {
      return (
        <div className="flex h-screen items-center justify-center text-muted-foreground">
          <Loader2 className="h-6 w-6 animate-spin" />
        </div>
      );
    }
    return <Navigate to="/login" replace />;
  }
  return <AppLayout {...useContext(ThemeContext)} />;
}

const router = createBrowserRouter([
  {
    element: <Root />,
    children: [
      { path: "/login", element: <LoginRoute /> },
      {
        element: <LayoutRoute />,
        children: [
          { path: "/", element: <Dashboard /> },
          { path: "/clients", element: <Clients /> },
          { path: "/clients/:guid", element: <ClientDetail /> },
          { path: "/clients/:guid/edit", element: <ClientForm /> },
          { path: "/campaigns", element: <Campaigns /> },
          { path: "/campaigns/new", element: <CampaignNew /> },
          { path: "/campaigns/:guid", element: <CampaignDetail /> },
          { path: "/jobs", element: <Jobs /> },
          { path: "/jobs/:id", element: <JobDetail /> },
          { path: "/console", element: <Console /> },
          { path: "/console/instance/:instance", element: <InstanceLog /> },
          { path: "/logs", element: <LogsView /> },
          { path: "/credentials", element: <Credentials /> },
          { path: "/attempts", element: <Attempts /> },
          { path: "/emails", element: <Emails /> },
          { path: "/tenants", element: <Tenants /> },
          { path: "/utilization", element: <Utilization /> },
          { path: "/resources/wordlists", element: <Wordlists /> },
          { path: "/resources/wordlists/:guid", element: <WordlistEdit /> },
          { path: "/hosts", element: <Hosts /> },
          { path: "/hosts/:guid", element: <HostDetail /> },
          { path: "/hosts/:guid/edit", element: <HostNew /> },
          { path: "/pools", element: <Pools /> },
          { path: "/pools/:guid/edit", element: <PoolNew /> },
          { path: "/audit", element: <Audit /> },
          { path: "/webhooks", element: <Webhooks /> },
          { path: "/webhooks/:guid/edit", element: <WebhookNew /> },
          { path: "/settings", element: <SettingsPage /> },
          { path: "/account", element: <Account /> },
        ],
      },
      { path: "*", element: <Navigate to="/" replace /> },
    ],
  },
]);

export default function App() {
  const [darkMode, setDarkMode] = useState(initialDark);
  useEffect(() => {
    document.documentElement.classList.toggle("dark", darkMode);
    try {
      localStorage.setItem(THEME_KEY, darkMode ? "dark" : "light");
    } catch { /* ignore */ }
  }, [darkMode]);
  return (
    <ThemeContext.Provider value={{ darkMode, setDarkMode }}>
      <RouterProvider router={router} />
    </ThemeContext.Provider>
  );
}
