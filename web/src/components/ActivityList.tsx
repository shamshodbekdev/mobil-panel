"use client";

import clsx from "clsx";
import { Activity as ActivityIcon, Check, X } from "lucide-react";
import { relativeTime } from "@/lib/format";
import { useI18n } from "@/lib/i18n";
import type { ActivityItem } from "@/lib/types";

export function ActivityList({ items }: { items: ActivityItem[] }) {
  const { m, locale } = useI18n();
  if (items.length === 0)
    return (
      <div className="flex items-center gap-3 px-1 py-4 text-sm text-fg-faint">
        <ActivityIcon className="size-4" aria-hidden /> {m.home.noActivity}
      </div>
    );
  return (
    <ol className="relative space-y-1">
      {items.map((a) => (
        <li key={a.id} className="flex items-start gap-3 rounded-2xl px-1 py-2.5">
          <span className={clsx("mt-0.5 grid size-7 shrink-0 place-items-center rounded-full", a.ok ? "bg-tint-emerald text-ink-emerald" : "bg-tint-rose text-ink-rose")}>
            {a.ok ? <Check className="size-3.5" aria-hidden /> : <X className="size-3.5" aria-hidden />}
          </span>
          <div className="min-w-0 flex-1">
            <p className="text-[14px] font-medium">
              {m.activity.actions[a.action] ?? a.action}
              {!a.ok && <span className="ml-1.5 text-xs font-semibold text-bad">· {m.activity.failed}</span>}
            </p>
            <p className="truncate font-mono text-[12px] text-fg-faint">{a.target}</p>
          </div>
          <time dateTime={a.created_at} className="shrink-0 pt-0.5 text-[11px] text-fg-faint">
            {relativeTime(a.created_at, locale)}
          </time>
        </li>
      ))}
    </ol>
  );
}
