"use client";

import { ChevronLeft } from "lucide-react";
import { useRouter } from "next/navigation";
import { IconButton } from "@/components/ui";
import { useI18n } from "@/lib/i18n";

export function PageHeader({ title, subtitle, back, actions }: { title: string; subtitle?: string; back?: string | true; actions?: React.ReactNode }) {
  const router = useRouter();
  const { m } = useI18n();
  return (
    <header className="pt-safe sticky top-0 z-20 bg-background">
      <div className="flex min-h-16 items-center gap-1 px-3 py-1.5">
        {back && (
          <IconButton label={m.common.back} onClick={() => (back === true ? router.back() : router.push(back))}>
            <ChevronLeft className="size-6" />
          </IconButton>
        )}
        <div className={back ? "min-w-0 flex-1" : "min-w-0 flex-1 pl-2"}>
          <h1 className="truncate text-[22px] leading-tight font-extrabold tracking-tight">{title}</h1>
          {subtitle && <p className="line-clamp-2 text-[13px] leading-snug text-fg-faint">{subtitle}</p>}
        </div>
        {actions && <div className="flex items-center">{actions}</div>}
      </div>
    </header>
  );
}

export function ReadOnlyBanner() {
  const { m } = useI18n();
  return (
    <div role="status" className="mx-4 mb-3 rounded-2xl border border-amber-500/30 bg-tint-amber px-4 py-3 text-[13px] font-medium text-ink-amber">
      {m.errors.account_suspended}
    </div>
  );
}
