import { Link } from "react-router-dom";
import { Rocket, PlayCircle, KeyRound, Server, UserCheck } from "lucide-react";
import {
  ResponsiveContainer, PieChart, Pie, Cell, Tooltip, Legend,
  AreaChart, Area, XAxis, YAxis, CartesianGrid,
} from "recharts";
import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { PageHeader, StatCard, Table, Badge, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Card, CardContent, CardHeader } from "components/ui/card";

// Status -> chart hex (consistent with the status badges across the app).
const STATUS_HEX = {
  pending: "#eab308", running: "#3b82f6", completed: "#22c55e",
  failed: "#ef4444", cancelled: "#9ca3af",
};

function ChartTooltip({ active, payload, label }) {
  if (!active || !payload?.length) return null;
  return (
    <div className="rounded-md border border-border bg-popover px-3 py-2 text-xs shadow-lg">
      {label && <div className="mb-1 font-medium">{label}</div>}
      {payload.map((p) => (
        <div key={p.name} className="flex items-center gap-2">
          <span className="inline-block h-2 w-2 rounded-full" style={{ background: p.color || p.payload?.fill }} />
          {p.name}: <span className="font-medium">{p.value}</span>
        </div>
      ))}
    </div>
  );
}

export default function Dashboard() {
  const call = useCall();
  const { t } = useI18n();
  const { data: stats, loading } = useAsync(() => call("dashboard_stats"), []);
  const { data: campaigns } = useAsync(() => call("campaign_list"), []);

  if (loading || !stats) return <Spinner />;

  const STATUS_LABEL = {
    pending: t("dashboard.status.pending"), running: t("dashboard.status.running"),
    completed: t("dashboard.status.completed"), failed: t("dashboard.status.failed"),
    cancelled: t("dashboard.status.cancelled"),
  };

  const jobData = Object.entries(stats.jobs_by_status || {}).map(([k, v]) => ({
    name: STATUS_LABEL[k] || k, value: v, key: k,
  }));
  const credsByDay = (stats.creds_by_day || []).map((d) => ({ date: d.date.slice(5), count: d.count }));
  const existentByDay = (stats.existent_by_day || []).map((d) => ({ date: d.date.slice(5), count: d.count }));
  const list = campaigns || [];

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("dashboard.title")}
        subtitle={t("dashboard.subtitle")}
        actions={<Link to="/campaigns/new"><Button size="sm"><Rocket className="h-4 w-4" /> {t("dashboard.newCampaign")}</Button></Link>}
      />

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-5">
        <StatCard label={t("dashboard.campaigns")} value={stats.campaigns} color="text-blue-500" border="border-l-blue-500" icon={Rocket} />
        <StatCard label={t("dashboard.running")} value={stats.running} color="text-green-500" border="border-l-green-500" icon={PlayCircle} />
        <StatCard label={t("dashboard.confirmedUsers")} value={stats.existent_users} color="text-violet-400" border="border-l-violet-400" icon={UserCheck} />
        <StatCard label={t("dashboard.credentials")} value={stats.credentials} color="text-emerald-500" border="border-l-emerald-500" icon={KeyRound} />
        <StatCard label={t("dashboard.hostsActive")} value={`${stats.hosts_healthy}/${stats.hosts_total}`} color="text-cyan-500" border="border-l-cyan-500" icon={Server} />
      </div>

      <div className="grid gap-6 lg:grid-cols-2">
        <Card>
          <CardHeader><h2 className="font-semibold">{t("dashboard.jobsByStatus")}</h2></CardHeader>
          <CardContent>
            {jobData.length === 0 ? (
              <p className="py-12 text-center text-sm text-muted-foreground">{t("dashboard.noJobs")}</p>
            ) : (
              <ResponsiveContainer width="100%" height={260}>
                <PieChart>
                  <Pie data={jobData} dataKey="value" nameKey="name" innerRadius={60} outerRadius={90} paddingAngle={2}>
                    {jobData.map((d) => <Cell key={d.key} fill={STATUS_HEX[d.key] || "#6b7280"} />)}
                  </Pie>
                  <Tooltip content={<ChartTooltip />} />
                  <Legend />
                </PieChart>
              </ResponsiveContainer>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader><h2 className="font-semibold">{t("dashboard.credsByDay")}</h2></CardHeader>
          <CardContent>
            <ResponsiveContainer width="100%" height={260}>
              <AreaChart data={credsByDay} margin={{ top: 8, right: 8, left: -20, bottom: 0 }}>
                <defs>
                  <linearGradient id="gcreds" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="5%" stopColor="#22c55e" stopOpacity={0.5} />
                    <stop offset="95%" stopColor="#22c55e" stopOpacity={0} />
                  </linearGradient>
                </defs>
                <CartesianGrid strokeDasharray="3 3" stroke="hsl(var(--border))" />
                <XAxis dataKey="date" stroke="hsl(var(--muted-foreground))" fontSize={11} />
                <YAxis allowDecimals={false} stroke="hsl(var(--muted-foreground))" fontSize={11} />
                <Tooltip content={<ChartTooltip />} />
                <Area type="monotone" dataKey="count" name={t("dashboard.credentials")} stroke="#22c55e" fill="url(#gcreds)" strokeWidth={2} />
              </AreaChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>

        <Card>
          <CardHeader><h2 className="font-semibold">{t("dashboard.existentByDay")}</h2></CardHeader>
          <CardContent>
            <ResponsiveContainer width="100%" height={260}>
              <AreaChart data={existentByDay} margin={{ top: 8, right: 8, left: -20, bottom: 0 }}>
                <defs>
                  <linearGradient id="gusers" x1="0" y1="0" x2="0" y2="1">
                    <stop offset="5%" stopColor="#a78bfa" stopOpacity={0.5} />
                    <stop offset="95%" stopColor="#a78bfa" stopOpacity={0} />
                  </linearGradient>
                </defs>
                <CartesianGrid strokeDasharray="3 3" stroke="hsl(var(--border))" />
                <XAxis dataKey="date" stroke="hsl(var(--muted-foreground))" fontSize={11} />
                <YAxis allowDecimals={false} stroke="hsl(var(--muted-foreground))" fontSize={11} />
                <Tooltip content={<ChartTooltip />} />
                <Area type="monotone" dataKey="count" name={t("dashboard.confirmedUsers")} stroke="#a78bfa" fill="url(#gusers)" strokeWidth={2} />
              </AreaChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>
      </div>

      <div>
        <h2 className="mb-3 text-lg font-semibold">{t("dashboard.recentCampaigns")}</h2>
        <Table
          rowKey={(c) => c.GUID}
          empty={t("dashboard.emptyCampaigns")}
          columns={[
            { key: "name", header: t("common.name"), render: (c) => <Link className="font-medium text-primary hover:underline" to={`/campaigns/${c.GUID}`}>{c.Name}</Link> },
            { key: "mode", header: t("dashboard.mode"), render: (c) => c.Mode },
            { key: "domain", header: t("common.domain"), render: (c) => c.Domain || "—" },
            { key: "status", header: t("common.status"), render: (c) => <Badge status={c.Status} /> },
            { key: "jobs", header: t("dashboard.jobs"), render: (c) => c.TotalJobs },
            { key: "created", header: t("dashboard.created"), render: (c) => fmtDate(c.CreatedAt) },
          ]}
          rows={list.slice(0, 10)}
        />
      </div>
    </div>
  );
}
