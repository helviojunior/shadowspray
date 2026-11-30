import { useEffect, useRef, useState } from "react";
import { Save, Upload } from "lucide-react";
import { useCall } from "lib/ss";
import { useI18n } from "i18n";
import { useUiSettings } from "contexts/UiSettingsContext";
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
  userEnumMin: "spray.userenum_min_lines",
  userEnumMax: "spray.userenum_max_lines",
  sprayMin: "spray.spray_min_lines",
  sprayMax: "spray.spray_max_lines",
};
const B = {
  logoUrl: "branding.logo_url",
  faviconUrl: "branding.favicon_url",
  logoAlign: "branding.logo_align",
  sidebarColor: "branding.sidebar_active_color",
};

export default function SettingsPage() {
  const call = useCall();
  const { t } = useI18n();
  const { refresh } = useUiSettings();
  const [v, setV] = useState(null);
  const [b, setB] = useState(null);
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState(false);
  const logoRef = useRef(null);
  const faviconRef = useRef(null);

  useEffect(() => {
    (async () => {
      const entries = await Promise.all(
        Object.entries(KEYS).map(async ([k, key]) => [k, (await call("settings_get", { key })).value || ""])
      );
      setV(Object.fromEntries(entries));
      const br = await call("branding_get");
      setB({ logoUrl: br.logo_url || "", faviconUrl: br.favicon_url || "", logoAlign: br.logo_align || "left", sidebarColor: br.sidebar_active_color || "#34d399" });
    })();
  }, [call]);

  const set = (k, val) => { setV((p) => ({ ...p, [k]: val })); setSaved(false); };
  const setBr = (k, val) => { setB((p) => ({ ...p, [k]: val })); setSaved(false); };

  const fileToB64 = (file) => new Promise((res, rej) => {
    const r = new FileReader();
    r.onload = () => res(String(r.result).split(",")[1]);
    r.onerror = rej;
    r.readAsDataURL(file);
  });

  const upload = async (kind, file) => {
    if (!file) return;
    const data = await fileToB64(file);
    const r = await call("branding_upload", { kind, file_name: file.name, data });
    setBr(kind === "favicon" ? "faviconUrl" : "logoUrl", r.url);
    refresh();
  };

  const save = async () => {
    setBusy(true);
    try {
      for (const [k, key] of Object.entries(KEYS)) await call("settings_set", { key, value: String(v[k] ?? "") });
      await call("settings_set", { key: B.logoUrl, value: b.logoUrl });
      await call("settings_set", { key: B.faviconUrl, value: b.faviconUrl });
      await call("settings_set", { key: B.logoAlign, value: b.logoAlign });
      await call("settings_set", { key: B.sidebarColor, value: b.sidebarColor });
      refresh();
      setSaved(true);
    } finally { setBusy(false); }
  };

  if (!v || !b) return <Spinner />;

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("settings.title")}
        subtitle={t("settings.subtitle")}
        actions={<Button size="sm" onClick={save} loading={busy}><Save className="h-4 w-4" /> {t("common.save")}</Button>}
      />
      {saved && <div className="rounded-md border border-green-500/40 bg-green-500/10 px-3 py-2 text-sm text-green-500">{t("settings.saved")}</div>}

      <Card>
        <CardHeader><h2 className="font-semibold">{t("settings.appearance")}</h2><p className="text-sm text-muted-foreground">{t("settings.appearanceDesc")}</p></CardHeader>
        <CardContent className="grid gap-4 lg:grid-cols-2">
          <div className="space-y-1.5">
            <Label>{t("settings.logoUrl")}</Label>
            <div className="flex gap-2">
              <Input value={b.logoUrl} onChange={(e) => setBr("logoUrl", e.target.value)} placeholder="https://.../logo.svg" />
              <input ref={logoRef} type="file" accept="image/*" className="hidden" onChange={(e) => upload("logo", e.target.files?.[0])} />
              <Button type="button" variant="outline" onClick={() => logoRef.current?.click()}><Upload className="h-4 w-4" /></Button>
            </div>
          </div>
          <div className="space-y-1.5">
            <Label>{t("settings.faviconUrl")}</Label>
            <div className="flex gap-2">
              <Input value={b.faviconUrl} onChange={(e) => setBr("faviconUrl", e.target.value)} placeholder="https://.../favicon.ico" />
              <input ref={faviconRef} type="file" accept="image/*,.ico" className="hidden" onChange={(e) => upload("favicon", e.target.files?.[0])} />
              <Button type="button" variant="outline" onClick={() => faviconRef.current?.click()}><Upload className="h-4 w-4" /></Button>
            </div>
          </div>
          <div className="space-y-1.5">
            <Label>{t("settings.logoAlign")}</Label>
            <select className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm" value={b.logoAlign} onChange={(e) => setBr("logoAlign", e.target.value)}>
              <option value="left">{t("settings.alignLeft")}</option>
              <option value="center">{t("settings.alignCenter")}</option>
              <option value="right">{t("settings.alignRight")}</option>
            </select>
          </div>
          <div className="space-y-1.5">
            <Label>{t("settings.sidebarColor")}</Label>
            <div className="flex items-center gap-2">
              <input type="color" value={b.sidebarColor} onChange={(e) => setBr("sidebarColor", e.target.value)} className="h-10 w-12 rounded border border-input bg-background" />
              <Input value={b.sidebarColor} onChange={(e) => setBr("sidebarColor", e.target.value)} className="max-w-[160px]" />
            </div>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader><h2 className="font-semibold">{t("settings.execution")}</h2></CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5"><Label>{t("settings.maxDockers")}</Label><Input type="number" value={v.maxDockers} onChange={(e) => set("maxDockers", e.target.value)} /></div>
          <div className="space-y-1.5"><Label>{t("settings.credsPerDocker")}</Label><Input type="number" value={v.credsPerDocker} onChange={(e) => set("credsPerDocker", e.target.value)} /></div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <h2 className="font-semibold">{t("settings.linesPerContainer")}</h2>
          <p className="text-sm text-muted-foreground">{t("settings.linesPerContainerDesc")}</p>
        </CardHeader>
        <CardContent className="space-y-4">
          <div>
            <div className="mb-2 text-sm font-medium">{t("settings.userEnum")}</div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5"><Label>{t("settings.minLines")}</Label><Input type="number" value={v.userEnumMin} onChange={(e) => set("userEnumMin", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>{t("settings.maxLines")}</Label><Input type="number" value={v.userEnumMax} onChange={(e) => set("userEnumMax", e.target.value)} /></div>
            </div>
          </div>
          <div>
            <div className="mb-2 text-sm font-medium">{t("settings.passwordSpray")}</div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5"><Label>{t("settings.minLines")}</Label><Input type="number" value={v.sprayMin} onChange={(e) => set("sprayMin", e.target.value)} /></div>
              <div className="space-y-1.5"><Label>{t("settings.maxLines")}</Label><Input type="number" value={v.sprayMax} onChange={(e) => set("sprayMax", e.target.value)} /></div>
            </div>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <h2 className="font-semibold">{t("settings.lockout")}</h2>
          <p className="text-sm text-muted-foreground">{t("settings.lockoutDesc")}</p>
        </CardHeader>
        <CardContent className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5"><Label>{t("settings.pwdLimit")}</Label><Input type="number" value={v.pwdLimit} onChange={(e) => set("pwdLimit", e.target.value)} placeholder={t("settings.pwdLimitPlaceholder")} /></div>
          <div className="space-y-1.5"><Label>{t("settings.pwdWindow")}</Label><Input type="number" value={v.pwdWindow} onChange={(e) => set("pwdWindow", e.target.value)} placeholder="24" /></div>
        </CardContent>
      </Card>
    </div>
  );
}
