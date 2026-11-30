import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Plus, Trash2, Building2, X, Search, ChevronUp } from "lucide-react";
import { useCall, fmtDate } from "lib/ss";
import { useI18n } from "i18n";
import { useDialog } from "contexts/DialogContext";
import { PageHeader, Table, Spinner, useAsync } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Card, CardContent } from "components/ui/card";

export default function Clients() {
  const call = useCall();
  const { t, tf } = useI18n();
  const navigate = useNavigate();
  const { confirm } = useDialog();
  const { data, loading, reload } = useAsync(() => call("client_list"), []);

  const [name, setName] = useState("");
  const [domains, setDomains] = useState([]);
  const [dom, setDom] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [q, setQ] = useState("");
  const [showForm, setShowForm] = useState(false);

  const addDomain = () => {
    const d = dom.trim().toLowerCase();
    if (d && !domains.includes(d)) setDomains([...domains, d]);
    setDom("");
  };

  const create = async (e) => {
    e.preventDefault();
    if (domains.length === 0) { setErr(t("clients.errNoDomain")); return; }
    setBusy(true); setErr("");
    try {
      await call("client_create", { name, domains });
      setName(""); setDomains([]); setDom("");
      setShowForm(false);
      reload();
    } catch (e2) { setErr(e2.message || t("common.failed")); }
    finally { setBusy(false); }
  };

  const del = async (c) => {
    if (await confirm({ title: tf("clients.confirmRemove", { name: c.Name }), variant: "danger" })) {
      await call("client_delete", { guid: c.GUID });
      reload();
    }
  };

  const list = (data || []).filter((c) =>
    !q || c.Name.toLowerCase().includes(q.toLowerCase()) || (c.Domains || []).some((d) => d.includes(q.toLowerCase()))
  );

  return (
    <div className="space-y-6">
      <PageHeader title={t("clients.title")} subtitle={t("clients.subtitle")} actions={
        <Button size="sm" variant={showForm ? "outline" : "default"} onClick={() => setShowForm((v) => !v)}>
          {showForm ? <ChevronUp className="h-4 w-4" /> : <Plus className="h-4 w-4" />} {showForm ? t("common.close") : t("clients.addClient")}
        </Button>
      } />

      {/* Novo cliente */}
      {showForm && (
      <Card>
        <div className="p-6">
          <h2 className="font-semibold">{t("clients.newClient")}</h2>
          <p className="mb-4 text-sm text-muted-foreground">{t("clients.newClientDesc")}</p>
          <form onSubmit={create} className="space-y-4">
            {err && <div className="rounded-md border border-red-500/40 bg-red-500/10 px-3 py-2 text-sm text-red-500">{err}</div>}
            <div className="grid gap-4 lg:grid-cols-2">
              <div className="space-y-1.5"><Label>{t("clients.clientName")}</Label><Input value={name} onChange={(e) => setName(e.target.value)} placeholder="ACME Corp" required /></div>
              <div className="space-y-1.5">
                <Label>{t("common.domains")}</Label>
                <div className="flex gap-2">
                  <Input value={dom} onChange={(e) => setDom(e.target.value)} onKeyDown={(e) => e.key === "Enter" && (e.preventDefault(), addDomain())} placeholder="empresa.com" />
                  <Button type="button" variant="outline" onClick={addDomain}><Plus className="h-4 w-4" /></Button>
                </div>
              </div>
            </div>
            {domains.length > 0 && (
              <div className="flex flex-wrap gap-2">
                {domains.map((d) => (
                  <span key={d} className="inline-flex items-center gap-1 rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">
                    {d}<button type="button" onClick={() => setDomains(domains.filter((x) => x !== d))}><X className="h-3 w-3" /></button>
                  </span>
                ))}
              </div>
            )}
            <Button type="submit" loading={busy}><Plus className="h-4 w-4" /> {t("clients.addClient")}</Button>
          </form>
        </div>
      </Card>
      )}

      {/* Clientes cadastrados */}
      <Card>
        <div className="flex flex-wrap items-center justify-between gap-3 p-6 pb-3">
          <div>
            <h2 className="font-semibold">{t("clients.registered")}</h2>
            <p className="text-sm text-muted-foreground">{tf("clients.countInSystem", { n: (data || []).length })}</p>
          </div>
          <div className="relative w-full max-w-xs">
            <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input className="pl-9" placeholder={t("clients.searchPlaceholder")} value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
        </div>
        <CardContent>
          {loading ? <Spinner /> : (
            <Table
              rowKey={(c) => c.GUID}
              onRowClick={(c) => navigate(`/clients/${c.GUID}`)}
              empty={t("clients.empty")}
              columns={[
                { key: "name", header: t("common.name"), render: (c) => <span className="inline-flex items-center gap-2 font-medium"><Building2 className="h-4 w-4 text-muted-foreground" />{c.Name}</span> },
                { key: "domains", header: t("common.domains"), render: (c) => (c.Domains || []).join(", ") || "—" },
                { key: "count", header: "#", render: (c) => (c.Domains || []).length },
                { key: "created", header: t("common.created"), render: (c) => fmtDate(c.CreatedAt) },
                { key: "act", header: "", render: (c) => (
                  <div onClick={(e) => e.stopPropagation()}>
                    <button className="text-red-500 hover:underline" onClick={() => del(c)} title={t("common.remove")}><Trash2 className="h-4 w-4" /></button>
                  </div>
                ) },
              ]}
              rows={list}
            />
          )}
        </CardContent>
      </Card>
    </div>
  );
}
