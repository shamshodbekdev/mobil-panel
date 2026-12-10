"use client";

import { ArrowLeftRight, CheckCircle2, ChevronRight, Database, ExternalLink, Globe, LockKeyhole, Mail, PauseCircle, Table2, Upload } from "lucide-react";
import Link from "next/link";
import { ActivityList } from "@/components/ActivityList";
import { DiskChart } from "@/components/DiskChart";
import { useAccount } from "@/components/shell/AccountContext";
import { Wordmark } from "@/components/shell/Logo";
import { Card, IconButton, IconTile, Ring, Skeleton, type Tint } from "@/components/ui";
import { DASHBOARD_URL } from "@/lib/api";
import { megabytes } from "@/lib/format";
import { useResource } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { ActivityItem, UsagePoint } from "@/lib/types";

const shown = ["limit_webdomains", "limit_db", "limit_emails", "limit_ftp_users", "limit_scheduler", "limit_emaildomains"] as const;
const ringTints: Tint[] = ["blue", "emerald", "amber", "cyan", "rose", "violet"];

function SectionTitle({ children, action }: { children: React.ReactNode; action?: React.ReactNode }) {
  return (
    <div className="mt-8 mb-3 flex items-center justify-between px-1">
      <h2 className="text-[17px] font-bold tracking-tight">{children}</h2>
      {action}
    </div>
  );
}

export default function Overview() {
  const { m } = useI18n();
  const { account, usage, insights, readOnly } = useAccount();
  const activity = useResource<{ items: ActivityItem[] }>(`${insights}/activity`, { query: { limit: 5 } });
  const history = useResource<{ items: UsagePoint[] }>(`${insights}/usage/history`, { query: { days: 30 } });
  const base = `/a/${account.id}`;
  const site = account.domain || account.free_subdomain || "";

  const disk = usage?.find((u) => u.key === "limit_quota");
  const counters = shown.map((k) => usage?.find((u) => u.key === k)).filter((u) => u !== undefined);
  const diskPct = disk && disk.total > 0 ? Math.round((disk.used / disk.total) * 100) : null;

  // tasks in plain words: what people come to do, each with one line of explanation
  const tasks = [
    { href: `${base}/files?upload=1`, label: m.home.upload, hint: m.home.uploadHint, icon: Upload, tint: "blue" as const },
    { href: `${base}/ssl`, label: m.home.sslTask, hint: m.home.sslHint, icon: LockKeyhole, tint: "emerald" as const },
    { href: `${base}/sites?new=1`, label: m.home.newSite, hint: m.home.newSiteHint, icon: Globe, tint: "violet" as const },
    { href: `${base}/databases?new=1`, label: m.home.newDb, hint: m.home.newDbHint, icon: Database, tint: "cyan" as const },
    { href: `${base}/databases?pma=1`, label: m.db.phpmyadmin, hint: m.home.pmaHint, icon: Table2, tint: "amber" as const },
    { href: `${base}/mail?new=1`, label: m.home.newMailbox, hint: m.home.newMailboxHint, icon: Mail, tint: "rose" as const },
  ];

  return (
    <div className="pt-safe px-4">
      <header className="flex items-center gap-2 px-1 pt-4 pb-3">
        <Wordmark className="h-6" priority />
        <div className="flex-1" />
        <Link href="/?pick=1" aria-label={m.accounts.switch}>
          <IconButton label={m.accounts.switch} tabIndex={-1}>
            <ArrowLeftRight className="size-5" />
          </IconButton>
        </Link>
      </header>

      {/* the hosting at a glance: is it up, which site, how full */}
      <section className="animate-rise brand-hero relative overflow-hidden rounded-[28px] p-5 text-white shadow-pop">
        <p className="text-[13px] text-white/75">{m.home.greeting}</p>
        <h1 className="mt-0.5 truncate text-[26px] leading-tight font-extrabold tracking-tight">{site || account.panel_username}</h1>
        <p className="mt-2 inline-flex items-center gap-1.5 rounded-full bg-white/15 px-2.5 py-1 text-[12.5px] font-semibold">
          {readOnly ? <PauseCircle className="size-4 text-amber-300" aria-hidden /> : <CheckCircle2 className="size-4 text-emerald-300" aria-hidden />}
          {readOnly ? m.home.statusSuspended : m.home.statusOk}
        </p>

        <div className="mt-5 flex items-center gap-4">
          <div className="relative shrink-0 rounded-full bg-white/10 p-1">
            <Ring value={disk?.used ?? 0} total={disk?.total ?? 0} size={78} tint="cyan" />
            <span className="absolute inset-0 grid place-items-center text-[17px] font-extrabold">{diskPct === null ? "—" : `${diskPct}%`}</span>
          </div>
          <div className="min-w-0">
            <p className="text-[12.5px] text-white/75">{m.home.disk}</p>
            {disk ? (
              <p className="text-lg font-extrabold">
                {megabytes(disk.used)} <span className="text-sm font-medium text-white/70">/ {disk.total ? megabytes(disk.total) : m.common.unlimited}</span>
              </p>
            ) : (
              <Skeleton className="mt-1 h-6 w-32" />
            )}
            <p className="mt-0.5 truncate text-[12.5px] text-white/75">
              {m.home.plan}: {account.plan_code.toUpperCase()} · {account.panel_username}
            </p>
          </div>
        </div>

        {site && (
          <a href={`https://${site}`} target="_blank" rel="noreferrer" className="tap mt-5 flex h-12 items-center justify-center gap-2 rounded-2xl bg-white text-[15px] font-bold text-slate-900">
            <ExternalLink className="size-4.5" aria-hidden /> {m.home.openSite}
          </a>
        )}
      </section>

      {readOnly && (
        <div role="status" className="animate-rise mt-4 rounded-3xl border border-amber-500/30 bg-tint-amber p-4 text-ink-amber">
          <p className="text-[13.5px] font-medium">{m.home.suspendedBanner}</p>
          <a href={`${DASHBOARD_URL}/dashboard/billing`} className="mt-2 inline-block text-[14px] font-bold underline underline-offset-4">
            {m.home.payNow}
          </a>
        </div>
      )}

      <SectionTitle>{m.home.tasks}</SectionTitle>
      <Card className="divide-y divide-line overflow-hidden">
        {tasks.map((t, i) => (
          <Link
            key={t.href}
            href={t.href}
            aria-disabled={readOnly}
            className="tap animate-rise flex items-center gap-3.5 px-4 py-3.5 aria-disabled:pointer-events-none aria-disabled:opacity-45"
            style={{ animationDelay: `${40 + i * 35}ms` }}
          >
            <IconTile tint={t.tint}>
              <t.icon className="size-5" />
            </IconTile>
            <span className="min-w-0 flex-1">
              <span className="block text-[15.5px] font-semibold">{t.label}</span>
              <span className="block text-[13px] leading-snug text-fg-faint">{t.hint}</span>
            </span>
            <ChevronRight className="size-5 shrink-0 text-fg-ghost" aria-hidden />
          </Link>
        ))}
      </Card>

      {history.data && history.data.items.length > 1 && (
        <>
          <SectionTitle>{m.home.diskHistory}</SectionTitle>
          <Card className="p-4">
            <DiskChart points={history.data.items} label={m.home.diskHistory} />
          </Card>
        </>
      )}

      {counters.length > 0 && (
        <>
          <SectionTitle>{m.home.resources}</SectionTitle>
          <div className="grid grid-cols-3 gap-2.5">
            {counters.map((u, i) => (
              <Card key={u.key} className="animate-rise flex flex-col items-center p-3 text-center" style={{ animationDelay: `${i * 40}ms` }}>
                <div className="relative">
                  <Ring value={u.used} total={u.total} size={52} tint={ringTints[i % ringTints.length]} />
                  <span className="absolute inset-0 grid place-items-center text-[13px] font-bold">{u.used}</span>
                </div>
                <p className="mt-1.5 line-clamp-2 text-[12px] leading-tight font-semibold text-fg-muted">{(m.limits as Record<string, string>)[u.key] ?? u.label}</p>
                <p className="text-[11.5px] text-fg-faint">{u.total ? `/ ${u.total}` : "∞"}</p>
              </Card>
            ))}
          </div>
        </>
      )}

      <SectionTitle
        action={
          <Link href={`${base}/activity`} className="flex items-center text-[14px] font-semibold text-primary-600 dark:text-primary-400">
            {m.home.seeAll} <ChevronRight className="size-4" aria-hidden />
          </Link>
        }
      >
        {m.home.recent}
      </SectionTitle>
      <Card className="mb-6 px-3 py-1">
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
