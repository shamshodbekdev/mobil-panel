"use client";

import { FolderOpen, Gauge, Lock, PauseCircle, PlayCircle, ShieldCheck, Trash2 } from "lucide-react";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { useState } from "react";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader, ReadOnlyBanner } from "@/components/shell/PageHeader";
import { Badge, Button, Card, ConfirmSheet, ErrorState, IconTile, Segmented, Skeleton, Toggle, useToast } from "@/components/ui";
import { api } from "@/lib/api";
import { errorText, useAction, useResource } from "@/lib/hooks";
import { fmt, useI18n } from "@/lib/i18n";
import type { SiteDetail } from "@/lib/types";

export default function SitePage() {
  const { m } = useI18n();
  const { panel, account, readOnly } = useAccount();
  const name = decodeURIComponent(useParams<{ site: string }>().site);
  const url = `${panel}/sites/${encodeURIComponent(name)}`;
  const site = useResource<SiteDetail>(url);
  const run = useAction();
  const toast = useToast();
  const router = useRouter();
  const [saving, setSaving] = useState<string | null>(null);
  const [confirm, setConfirm] = useState(false);
  const [issuing, setIssuing] = useState(false);

  const patch = async (field: string, body: Record<string, unknown>) => {
    setSaving(field);
    const r = await run(() => api<SiteDetail>(url, { method: "PATCH", body }), m.sites.updated);
    setSaving(null);
    if (r.ok) site.mutate(() => r.value);
  };

  const action = async (path: string) => {
    const r = await run(() => api(`${url}/${path}`, { method: "POST" }));
    if (r.ok) await site.reload();
  };

  const s = site.data;
  const disabled = readOnly || saving !== null;
  const home = s?.home ? `/${s.home.replace(/^\/+/, "")}` : `/www/${name}`;

  return (
    <div>
      <PageHeader title={name} subtitle={s?.aliases} back={`/a/${account.id}/sites`} />
      {readOnly && <ReadOnlyBanner />}
      {site.error ? <ErrorState message={errorText(site.error, m)} onRetry={site.reload} /> : null}
      {!s && !site.error && (
        <div className="space-y-4 px-4">
          <Skeleton className="h-32 rounded-3xl" />
          <Skeleton className="h-48 rounded-3xl" />
        </div>
      )}
      {s && (
        <div className="space-y-4 px-4 pb-4">
          {/* SSL */}
          <Card className="animate-rise p-4">
            <div className="flex items-center gap-3">
              <IconTile tint={s.ssl ? "emerald" : "amber"}>
                <Lock className="size-5" />
              </IconTile>
              <div className="min-w-0 flex-1">
                <p className="font-semibold">{m.sites.ssl}</p>
                <p className="text-xs text-fg-faint">{s.ssl ? `${m.sites.sslActive} · ${s.ssl_cert}` : m.sites.sslNone}</p>
              </div>
              <Badge tone={s.ssl ? "ok" : "warn"}>{s.ssl ? m.common.on : m.common.off}</Badge>
            </div>
            {(!s.ssl || s.ssl_cert === "selfsigned") && (
              <Button
                className="mt-4 w-full"
                variant="secondary"
                icon={<ShieldCheck className="size-4 text-ink-emerald" />}
                disabled={readOnly}
                loading={issuing}
                onClick={async () => {
                  setIssuing(true);
                  const r = await run(() => api(`${url}/ssl`, { method: "POST" }));
                  setIssuing(false);
                  if (r.ok) toast(m.sites.sslRequested);
                }}
              >
                {m.sites.issueSSL}
              </Button>
            )}
          </Card>

          {/* PHP */}
          <Card className="animate-rise p-4" style={{ animationDelay: "40ms" }}>
            <p className="mb-3 font-semibold">{m.sites.php}</p>
            <div className="no-scrollbar -mx-1 flex gap-2 overflow-x-auto px-1">
              {s.php_versions.map((v) => (
                <button
                  key={v.key}
                  disabled={disabled}
                  onClick={() => v.key !== s.php_version && patch("php", { php_version: v.key })}
                  aria-pressed={v.key === s.php_version}
                  className="tap shrink-0 rounded-2xl border border-line-strong px-4 py-2.5 text-sm font-bold disabled:opacity-60 aria-pressed:border-transparent aria-pressed:bg-gradient-to-br aria-pressed:from-violet-500 aria-pressed:to-primary-600 aria-pressed:text-white"
                >
                  {saving === "php" && v.key !== s.php_version ? "…" : v.key}
                </button>
              ))}
            </div>
          </Card>

          {/* security */}
          <Card className="animate-rise divide-y divide-line px-4 py-1" style={{ animationDelay: "80ms" }}>
            <h2 className="flex items-center gap-2 pt-3 pb-1 text-[13px] font-bold tracking-wide text-fg-faint uppercase">
              <ShieldCheck className="size-4" aria-hidden /> {m.sites.security}
            </h2>
            <Toggle label={m.sites.httpsRedirect} checked={s.redirect_http} disabled={disabled || !s.ssl} onChange={(v) => patch("redirect", { redirect_http: v })} />
            <Toggle label={m.sites.hsts} hint={m.sites.hstsHint} checked={s.hsts} disabled={disabled || !s.ssl} onChange={(v) => patch("hsts", { hsts: v })} />
            <div className="py-3">
              <p className="mb-2 text-[15px] font-medium">{m.sites.www}</p>
              <Segmented
                label={m.sites.www}
                value={s.redirect_www}
                onChange={(v) => !disabled && patch("www", { redirect_www: v })}
                options={[
                  { value: "off_www", label: m.sites.wwwOff },
                  { value: "to_www", label: m.sites.wwwTo },
                  { value: "from_www", label: m.sites.wwwFrom },
                ]}
              />
            </div>
          </Card>

          {/* performance */}
          <Card className="animate-rise divide-y divide-line px-4 py-1" style={{ animationDelay: "120ms" }}>
            <h2 className="flex items-center gap-2 pt-3 pb-1 text-[13px] font-bold tracking-wide text-fg-faint uppercase">
              <Gauge className="size-4" aria-hidden /> {m.sites.performance}
            </h2>
            <Toggle label={m.sites.gzip} checked={s.gzip} disabled={disabled} onChange={(v) => patch("gzip", { gzip: v })} />
            <Toggle label={m.sites.cache} checked={s.cache} disabled={disabled} onChange={(v) => patch("cache", { cache: v })} />
          </Card>

          <Link href={`/a/${account.id}/files?path=${encodeURIComponent(home)}`} className="tap block">
            <Card className="flex items-center gap-3 p-4">
              <IconTile tint="blue">
                <FolderOpen className="size-5" />
              </IconTile>
              <div className="min-w-0">
                <p className="font-semibold">{m.sites.openFiles}</p>
                <p className="truncate font-mono text-xs text-fg-faint">{home}</p>
              </div>
            </Card>
          </Link>

          {!readOnly && (
            <div className="grid grid-cols-2 gap-3 pt-2">
              <Button variant="secondary" icon={s.active ? <PauseCircle className="size-4" /> : <PlayCircle className="size-4" />} onClick={() => action(s.active ? "suspend" : "resume")}>
                {s.active ? m.sites.suspend : m.sites.resume}
              </Button>
              <Button variant="secondary" className="text-bad" icon={<Trash2 className="size-4" />} onClick={() => setConfirm(true)}>
                {m.common.delete}
              </Button>
            </div>
          )}
        </div>
      )}
      <ConfirmSheet
        open={confirm}
        danger
        onClose={() => setConfirm(false)}
        title={m.common.delete}
        message={fmt(m.sites.deleteConfirm, { name })}
        confirmLabel={m.common.delete}
        onConfirm={async () => {
          const r = await run(() => api(url, { method: "DELETE" }));
          if (r.ok) router.replace(`/a/${account.id}/sites`);
        }}
      />
    </div>
  );
}
