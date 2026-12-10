"use client";

import clsx from "clsx";
import { FolderOpen, Globe, House, LayoutGrid, WifiOff } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useMemo } from "react";
import { ErrorState, Skeleton } from "@/components/ui";
import { errorText, useOnline, useResource } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Account, Usage } from "@/lib/types";
import { AccountContext } from "./AccountContext";

export function AccountShell({ id, children }: { id: string; children: React.ReactNode }) {
  const { m } = useI18n();
  const panel = `/api/panel/v1/accounts/${encodeURIComponent(id)}`;
  const overview = useResource<{ account: Account; usage: Usage[] | null }>(panel);
  const online = useOnline();
  const pathname = usePathname();

  const ctx = useMemo(
    () =>
      overview.data && {
        account: overview.data.account,
        usage: overview.data.usage,
        panel,
        insights: `/api/insights/v1/accounts/${encodeURIComponent(id)}`,
        readOnly: overview.data.account.status !== "active",
        reload: overview.reload,
      },
    [overview.data, overview.reload, panel, id]
  );

  const base = `/a/${id}`;
  const tabs = [
    { href: base, label: m.nav.home, icon: House, exact: true },
    { href: `${base}/files`, label: m.nav.files, icon: FolderOpen },
    { href: `${base}/sites`, label: m.nav.sites, icon: Globe },
    { href: `${base}/more`, label: m.nav.more, icon: LayoutGrid, also: ["databases", "ftp", "cron", "mail", "webhook", "ssl", "activity"] },
  ];

  let body: React.ReactNode;
  if (ctx) body = <AccountContext.Provider value={ctx}>{children}</AccountContext.Provider>;
  else if (overview.error) body = <ErrorState message={errorText(overview.error, m)} onRetry={overview.reload} />;
  else
    body = (
      <div className="space-y-4 px-5 pt-6">
        <Skeleton className="h-8 w-1/2" />
        <Skeleton className="h-36 w-full rounded-3xl" />
        <Skeleton className="h-24 w-full rounded-3xl" />
      </div>
    );

  return (
    <div className="mx-auto min-h-dvh max-w-lg">
      {!online && (
        <div role="status" className="pt-safe sticky top-0 z-40 flex items-center justify-center gap-2 bg-amber-500 px-4 py-2 text-[13px] font-semibold text-black">
          <WifiOff className="size-4" aria-hidden /> {m.offline.title}
        </div>
      )}
      <main className="pb-[calc(env(safe-area-inset-bottom)+88px)]">{body}</main>
      <nav
        aria-label="Main"
        className="pb-safe fixed inset-x-0 bottom-0 z-30 mx-auto max-w-lg border-t border-line bg-surface/95 backdrop-blur-2xl backdrop-saturate-150"
      >
        <ul className="grid grid-cols-4">
          {tabs.map((t) => {
            const section = pathname.slice(base.length + 1).split("/")[0];
            const active = t.exact ? pathname === base : pathname.startsWith(t.href) || (t.also ?? []).includes(section);
            const Icon = t.icon;
            return (
              <li key={t.href}>
                <Link
                  href={t.href}
                  aria-current={active ? "page" : undefined}
                  className={clsx("tap flex flex-col items-center gap-1 pt-2.5 pb-2 text-[11px] font-semibold", active ? "text-primary-500 light:text-primary-600" : "text-fg-faint")}
                >
                  <span className={clsx("grid h-8 w-14 place-items-center rounded-full transition-colors", active && "bg-primary-500/12")}>
                    <Icon className="size-5.5" strokeWidth={active ? 2.4 : 2} aria-hidden />
                  </span>
                  {t.label}
                </Link>
              </li>
            );
          })}
        </ul>
      </nav>
    </div>
  );
}
