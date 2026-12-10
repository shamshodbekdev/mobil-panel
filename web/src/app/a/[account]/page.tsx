"use client";

import { ArrowLeftRight, ChevronRight, Database, Globe, Mail, Upload } from "lucide-react";
import Link from "next/link";
import { ActivityList } from "@/components/ActivityList";
import { DiskChart } from "@/components/DiskChart";
import { useAccount } from "@/components/shell/AccountContext";
import { Card, IconButton, IconTile, Ring, Skeleton, type Tint } from "@/components/ui";
import { DASHBOARD_URL } from "@/lib/api";
import { megabytes } from "@/lib/format";
import { useResource } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { ActivityItem, UsagePoint } from "@/lib/types";

const shown = ["limit_webdomains", "limit_db", "limit_emails", "limit_ftp_users", "limit_scheduler", "limit_emaildomains"] as const;
const ringTints: Tint[] = ["blue", "emerald", "amber", "cyan", "rose", "violet"];

export default function Overview() {
  const { m } = useI18n();
  const { account, usage, insights, readOnly } = useAccount();
  const activity = useResource<{ items: ActivityItem[] }>(`${insights}/activity`, { query: { limit: 5 } });
  const history = useResource<{ items: UsagePoint[] }>(`${insights}/usage/history`, { query: { days: 30 } });
  const base = `/a/${account.id}`;

  const disk = usage?.find((u) => u.key === "limit_quota");
  const counters = shown.map((k) => usage?.find((u) => u.key === k)).filter((u) => u !== undefined);
  const diskPct = disk && disk.total > 0 ? Math.round((disk.used / disk.total) * 100) : null;

  const quick = [
    { href: `${base}/files?upload=1`, label: m.home.upload, icon: Upload, tint: "blue" as const },
    { href: `${base}/sites?new=1`, label: m.home.newSite, icon: Globe, tint: "violet" as const },
    { href: `${base}/databases?new=1`, label: m.home.newDb, icon: Database, tint: "emerald" as const },
    { href: `${base}/mail?new=1`, label: m.home.newMailbox, icon: Mail, tint: "amber" as const },
  ];

  return (
    <div className="pt-safe px-4">
      <header className="flex items-center gap-3 px-1 pt-5 pb-4">
        <div className="min-w-0 flex-1">
          <p className="text-[13px] text-fg-faint">{m.home.greeting}</p>
          <h1 className="truncate text-2xl font-extrabold tracking-tight">{account.domain || account.panel_username}</h1>
        </div>
        <Link href="/?pick=1" aria-label={m.accounts.switch}>
          <IconButton label={m.accounts.switch} tabIndex={-1}>
            <ArrowLeftRight className="size-5" />
          </IconButton>
        </Link>
      </header>

      {readOnly && (
        <div role="status" className="animate-rise mb-4 rounded-3xl border border-amber-500/30 bg-tint-amber p-4 text-ink-amber">
          <p className="text-[13px] font-medium">{m.home.suspendedBanner}</p>
          <a href={`${DASHBOARD_URL}/invoices`} className="mt-2 inline-block text-[13px] font-bold underline underline-offset-4">
            {m.home.payNow}
          </a>
        </div>
      )}

      {/* disk: the one number people check most */}
      <Card className="animate-rise relative overflow-hidden p-5">
        <div aria-hidden className="pointer-events-none absolute -top-16 -right-16 size-48 rounded-full bg-gradient-to-br from-primary-500/25 via-violet-500/20 to-cyan-400/10 blur-2xl" />
        <div className="relative flex items-center gap-5">
          <div className="relative">
            <Ring value={disk?.used ?? 0} total={disk?.total ?? 0} size={92} tint="violet" />
            <span className="absolute inset-0 grid place-items-center text-lg font-extrabold">{diskPct === null ? "—" : `${diskPct}%`}</span>
          </div>
          <div className="min-w-0">
            <p className="text-[13px] font-semibold text-fg-faint">{m.home.disk}</p>
            {disk ? (
              <p className="text-xl font-extrabold tracking-tight">
                {megabytes(disk.used)} <span className="text-sm font-medium text-fg-faint">/ {disk.total ? megabytes(disk.total) : m.common.unlimited}</span>
              </p>
            ) : (
              <Skeleton className="mt-1 h-6 w-32" />
            )}
            <p className="mt-1 truncate text-xs text-fg-faint">
              {account.plan_code.toUpperCase()} · {account.panel_username}
            </p>
          </div>
        </div>
        {history.data && history.data.items.length > 1 && (
          <div className="relative mt-5">
            <DiskChart points={history.data.items} label={m.home.diskHistory} />
          </div>
        )}
      </Card>

      {/* quick actions */}
      <h2 className="mt-7 mb-3 px-1 text-[13px] font-bold tracking-wide text-fg-faint uppercase">{m.home.quick}</h2>
      <div className="grid grid-cols-4 gap-2">
        {quick.map((q, i) => (
          <Link
            key={q.href}
            href={q.href}
            aria-disabled={readOnly}
            className="tap animate-rise flex flex-col items-center gap-2 rounded-3xl p-2 text-center aria-disabled:pointer-events-none aria-disabled:opacity-40"
            style={{ animationDelay: `${60 + i * 40}ms` }}
          >
            <IconTile tint={q.tint} className="size-14 rounded-[20px]">
              <q.icon className="size-6" />
            </IconTile>
            <span className="text-[11.5px] leading-tight font-semibold text-fg-muted">{q.label}</span>
          </Link>
        ))}
      </div>

      {/* plan limits */}
      {counters.length > 0 && (
        <>
          <h2 className="mt-7 mb-3 px-1 text-[13px] font-bold tracking-wide text-fg-faint uppercase">{m.home.resources}</h2>
          <div className="grid grid-cols-3 gap-2.5">
            {counters.map((u, i) => (
              <Card key={u.key} className="animate-rise flex flex-col items-center p-3 text-center" style={{ animationDelay: `${i * 40}ms` }}>
                <div className="relative">
                  <Ring value={u.used} total={u.total} size={52} tint={ringTints[i % ringTints.length]} />
                  <span className="absolute inset-0 grid place-items-center text-[13px] font-bold">{u.used}</span>
                </div>
                <p className="mt-1.5 line-clamp-1 text-[11.5px] font-semibold text-fg-muted">
                  {(m.limits as Record<string, string>)[u.key] ?? u.label}
                </p>
                <p className="text-[11px] text-fg-faint">{u.total ? `/ ${u.total}` : "∞"}</p>
              </Card>
            ))}
          </div>
        </>
      )}

      {/* recent activity */}
      <div className="mt-7 mb-2 flex items-center justify-between px-1">
        <h2 className="text-[13px] font-bold tracking-wide text-fg-faint uppercase">{m.home.recent}</h2>
        <Link href={`${base}/activity`} className="flex items-center text-[13px] font-semibold text-primary-500 light:text-primary-600">
          {m.home.seeAll} <ChevronRight className="size-4" aria-hidden />
        </Link>
      </div>
      <Card className="mb-4 px-3 py-1">
        {activity.data ? (
          <ActivityList items={activity.data.items} />
        ) : (
          <div className="space-y-3 py-3">
            <Skeleton className="h-4 w-3/4" />
            <Skeleton className="h-4 w-1/2" />
          </div>
        )}
      </Card>
    </div>
  );
}
