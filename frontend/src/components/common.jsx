import { useCallback, useEffect, useState } from "react";
import { Loader2 } from "lucide-react";
import { cn } from "lib/utils";
import { STATUS_COLOR } from "lib/ss";
import { useI18n } from "i18n";

export function PageHeader({ title, subtitle, actions }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 className="text-2xl font-bold tracking-tight">{title}</h1>
        {subtitle && <p className="mt-1 text-sm text-muted-foreground">{subtitle}</p>}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </div>
  );
}

export function Badge({ status, children, className }) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium",
        STATUS_COLOR[status] || "border-border bg-muted text-muted-foreground",
        className
      )}
    >
      {children || status}
    </span>
  );
}

export function Spinner({ className }) {
  return <Loader2 className={cn("h-5 w-5 animate-spin text-muted-foreground", className)} />;
}

export function Empty({ children }) {
  return (
    <div className="flex flex-col items-center justify-center gap-2 py-12 text-center text-sm text-muted-foreground">
      {children}
    </div>
  );
}

export function StatCard({ label, value, color = "text-foreground", border = "border-l-border", icon: Icon, onClick, active = false, ring = "ring-primary" }) {
  const clickable = typeof onClick === "function";
  return (
    <div
      onClick={onClick}
      role={clickable ? "button" : undefined}
      tabIndex={clickable ? 0 : undefined}
      onKeyDown={clickable ? (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onClick(); } } : undefined}
      className={cn(
        "flex items-center justify-between rounded-lg border border-l-4 bg-card p-4",
        border,
        clickable && "cursor-pointer transition-all hover:shadow-md",
        active && cn("ring-2 ring-offset-1 ring-offset-background", ring),
      )}
    >
      <div>
        <div className={cn("text-2xl font-bold", color)}>{value}</div>
        <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">{label}</div>
      </div>
      {Icon && <Icon className={cn("h-6 w-6 opacity-70", color)} />}
    </div>
  );
}

// useAsync runs loader() on mount (and when deps change) and exposes
// {data, loading, error, reload}.
export function useAsync(loader, deps = []) {
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);

  const reload = useCallback(() => {
    let alive = true;
    setLoading(true);
    Promise.resolve(loader())
      .then((d) => alive && (setData(d), setError(null)))
      .catch((e) => alive && setError(e.message || String(e)))
      .finally(() => alive && setLoading(false));
    return () => { alive = false; };
  }, deps); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => reload(), [reload]);
  return { data, loading, error, reload };
}

// Table renders rows; pass onRowClick to make a whole row navigate (action
// cells should stopPropagation so their buttons still work).
export function Table({ columns, rows, empty, rowKey, onRowClick, rowClass }) {
  const { t } = useI18n();
  if (!rows || rows.length === 0) return <Empty>{empty || t("common.noResults")}</Empty>;
  return (
    <div className="overflow-x-auto rounded-lg border border-border">
      <table className="w-full text-sm">
        <thead>
          <tr className="border-b border-border bg-muted/40 text-left text-xs uppercase tracking-wide text-muted-foreground">
            {columns.map((c) => (
              <th key={c.key} className="px-3 py-2 font-medium">{c.header}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r, i) => (
            <tr
              key={rowKey ? rowKey(r) : i}
              onClick={onRowClick ? () => onRowClick(r) : undefined}
              className={cn(
                "border-b border-border/60 last:border-0 hover:bg-accent/40",
                onRowClick && "cursor-pointer",
                rowClass && rowClass(r)
              )}
            >
              {columns.map((c) => (
                <td key={c.key} className="px-3 py-2 align-middle">{c.render ? c.render(r) : r[c.key]}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
