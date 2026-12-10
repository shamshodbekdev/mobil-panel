"use client";

import { ChevronRight, Server, ShoppingBag } from "lucide-react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect } from "react";
import { Badge, Card, EmptyState, ErrorState, IconTile, ListSkeleton } from "@/components/ui";
import { Logo } from "@/components/shell/Logo";
import { DASHBOARD_URL } from "@/lib/api";
import { errorText, useResource } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Account, Items } from "@/lib/types";

function Accounts() {
  const { m } = useI18n();
  const router = useRouter();
  const pick = useSearchParams().get("pick") === "1";
  const { data, error, loading, reload } = useResource<Items<Account>>("/api/panel/v1/accounts");

  // one hosting: go straight to it
  useEffect(() => {
    if (!pick && data?.items.length === 1) router.replace(`/a/${data.items[0].id}`);
  }, [data, pick, router]);

  return (
    <main className="pt-safe mx-auto min-h-dvh max-w-lg px-5 pb-10">
      <div className="flex items-center gap-3 pt-6 pb-6">
        <Logo className="size-10" />
        <div>
          <h1 className="text-xl font-extrabold tracking-tight">{m.accounts.title}</h1>
          <p className="text-xs text-fg-faint">{m.accounts.choose}</p>
        </div>
      </div>
      {loading && !data && <ListSkeleton rows={3} />}
      {error ? <ErrorState message={errorText(error, m)} onRetry={reload} /> : null}
      {data && data.items.length === 0 && (
        <EmptyState
          icon={<Server className="size-7" />}
          title={m.accounts.empty}
          hint={m.accounts.emptyHint}
          action={
            <a href={`${DASHBOARD_URL}/hosting`} className="tap inline-flex h-11 items-center gap-2 rounded-2xl bg-primary-600 px-4 text-sm font-semibold text-white">
              <ShoppingBag className="size-4" aria-hidden /> {m.accounts.order}
            </a>
          }
        />
      )}
      <ul className="space-y-3">
        {data?.items.map((a, i) => (
          <li key={a.id} className="animate-rise" style={{ animationDelay: `${i * 50}ms` }}>
            <Link href={`/a/${a.id}`} className="tap block">
              <Card className="flex items-center gap-4 p-4">
                <IconTile tint={(["blue", "violet", "emerald", "amber"] as const)[i % 4]}>
                  <Server className="size-5" />
                </IconTile>
                <div className="min-w-0 flex-1">
                  <p className="truncate font-semibold">{a.domain || a.free_subdomain || a.panel_username}</p>
                  <p className="truncate text-xs text-fg-faint">
                    {a.plan_code.toUpperCase()} · {a.panel_username}
                  </p>
                </div>
                <Badge tone={a.status === "active" ? "ok" : "warn"}>{a.status === "active" ? m.accounts.active : m.accounts.suspended}</Badge>
                <ChevronRight className="size-5 text-fg-ghost" aria-hidden />
              </Card>
            </Link>
          </li>
        ))}
      </ul>
    </main>
  );
}

export default function Page() {
  return (
    <Suspense>
      <Accounts />
    </Suspense>
  );
}
