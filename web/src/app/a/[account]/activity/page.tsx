"use client";

import { useState } from "react";
import { ActivityList } from "@/components/ActivityList";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader } from "@/components/shell/PageHeader";
import { Button, Card, ErrorState, ListSkeleton } from "@/components/ui";
import { api } from "@/lib/api";
import { errorText, useAction, useResource } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { ActivityItem } from "@/lib/types";

type Page = { items: ActivityItem[]; next_before: number | null };

export default function ActivityPage() {
  const { m } = useI18n();
  const { insights } = useAccount();
  const first = useResource<Page>(`${insights}/activity`, { query: { limit: 30 } });
  const run = useAction();
  const [more, setMore] = useState<ActivityItem[]>([]);
  const [cursor, setCursor] = useState<number | null | undefined>(undefined);
  const [busy, setBusy] = useState(false);
  const next = cursor === undefined ? first.data?.next_before : cursor;

  return (
    <div>
      <PageHeader title={m.activity.title} subtitle={m.help.activity} back />
      <div className="px-4">
        {first.loading && !first.data && <ListSkeleton rows={6} />}
        {first.error ? <ErrorState message={errorText(first.error, m)} onRetry={first.reload} /> : null}
        {first.data && (
          <Card className="px-3 py-1">
            <ActivityList items={[...first.data.items, ...more]} />
          </Card>
        )}
        {next && (
          <Button
            variant="secondary"
            className="mt-4 w-full"
            loading={busy}
            onClick={async () => {
              setBusy(true);
              const r = await run(() => api<Page>(`${insights}/activity`, { query: { limit: 30, before: next } }));
              setBusy(false);
              if (r.ok) {
                setMore((xs) => [...xs, ...r.value.items]);
                setCursor(r.value.next_before);
              }
            }}
          >
            {m.activity.loadMore}
          </Button>
        )}
      </div>
    </div>
  );
}
