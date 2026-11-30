import { useEffect, useState } from "react";
import { Save } from "lucide-react";
import { useCall } from "lib/ss";
import { PageHeader, Spinner } from "components/common";
import { Button } from "components/ui/button";
import { Input } from "components/ui/input";
import { Label } from "components/ui/label";
import { Card, CardContent, CardHeader } from "components/ui/card";

const KEYS = {
  maxDockers: "spray.max_simultaneous_dockers",
  credsPerDocker: "spray.creds_per_docker",
  pwdLimit: "spray.pwd_per_user_limit",
  pwdWindow: "spray.pwd_per_user_window_hours",
};

export default function SettingsPage() {
  const call = useCall();
  const [v, setV] = useState(null);
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);

  useEffect(() => {
    (async () => {
      const entries = await Promise.all(
        Object.entries(KEYS).map(async ([k, key]) => [k, (await call("settings_get", { key })).value || ""])
      );
      setV(Object.fromEntries(entries));
    })();
  }, [call]);

  const set = (k, val) => { setV((p) => ({ ...p, [k]: val })); setSaved(false); };

  const save = async () => {
    setBusy(true);
    try {
      for (const [k, key] of Object.entries(KEYS)) await call("settings_set", { key, value: String(v[k] ?? "") });
      setSaved(true);
    } finally { setBusy(false); }
  };

  if (!v) return <Spinner />;

  return (
    <div className="max-w-2xl space-y-6">
      <PageHeader
        title="Configurações Gerais"
        subtitle="Parâmetros de execução e proteção contra lockout"
        actions={<Button size="sm" onClick={save} loading={busy}><Save className="h-4 w-4" /> Salvar</Button>}
      />
      {saved && <div className="rounded-md border border-green-500/40 bg-green-500/10 px-3 py-2 text-sm text-green-500">Configurações salvas.</div>}

      <Card>
        <CardHeader><h2 className="font-semibold">Execução</h2></CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-1.5">
            <Label>Processadores (dockers) simultâneos</Label>
            <Input type="number" value={v.maxDockers} onChange={(e) => set("maxDockers", e.target.value)} />
          </div>
          <div className="space-y-1.5">
            <Label>Credenciais (user/password) por docker</Label>
            <Input type="number" value={v.credsPerDocker} onChange={(e) => set("credsPerDocker", e.target.value)} />
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <h2 className="font-semibold">Proteção contra lockout</h2>
          <p className="text-sm text-muted-foreground">Limita quantas senhas distintas são testadas por usuário dentro de uma janela de tempo.</p>
        </CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label>Máx. senhas distintas por usuário</Label>
            <Input type="number" value={v.pwdLimit} onChange={(e) => set("pwdLimit", e.target.value)} placeholder="0 = desativado" />
          </div>
          <div className="space-y-1.5">
            <Label>Janela (horas)</Label>
            <Input type="number" value={v.pwdWindow} onChange={(e) => set("pwdWindow", e.target.value)} placeholder="24" />
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
