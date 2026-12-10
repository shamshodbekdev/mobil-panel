"use client";

import clsx from "clsx";
import { Activity, Clock, Database, ExternalLink, LockKeyhole, LogOut, Mail, Smartphone, Table2, UploadCloud, Webhook } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader } from "@/components/shell/PageHeader";
import { Button, Card, IconTile, Segmented, type Tint } from "@/components/ui";
import { DASHBOARD_URL, currentClaims, logout } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import type { Locale } from "@/lib/settings";
import { useTheme } from "@/lib/theme";

type InstallPrompt = Event & { prompt: () => Promise<void> };

export default function More() {
  const { m, locale, setLocale } = useI18n();
  const { account } = useAccount();
  const [theme, setTheme] = useTheme();
  const [install, setInstall] = useState<InstallPrompt | null>(null);
  const [ios] = useState(() => typeof navigator !== "undefined" && /iphone|ipad|ipod/i.test(navigator.userAgent));
  const [standalone] = useState(() => typeof window === "undefined" || window.matchMedia("(display-mode: standalone)").matches);
  const email = currentClaims().email;
  const base = `/a/${account.id}`;

  useEffect(() => {
    const onPrompt = (e: Event) => {
      e.preventDefault();
      setInstall(e as InstallPrompt);
    };
    window.addEventListener("beforeinstallprompt", onPrompt);
    return () => window.removeEventListener("beforeinstallprompt", onPrompt);
  }, []);

  const sections: { href: string; label: string; icon: React.ComponentType<{ className?: string }>; tint: Tint }[] = [
    { href: `${base}/databases`, label: m.nav.databases, icon: Database, tint: "emerald" },
    { href: `${base}/databases?pma=1`, label: m.db.phpmyadmin, icon: Table2, tint: "amber" },
    { href: `${base}/mail`, label: m.nav.mail, icon: Mail, tint: "rose" },
    { href: `${base}/ftp`, label: m.nav.ftp, icon: UploadCloud, tint: "cyan" },
    { href: `${base}/cron`, label: m.nav.cron, icon: Clock, tint: "amber" },
    { href: `${base}/ssl`, label: m.nav.ssl, icon: LockKeyhole, tint: "emerald" },
    { href: `${base}/webhook`, label: m.nav.webhook, icon: Webhook, tint: "blue" },
    { href: `${base}/activity`, label: m.nav.activity, icon: Activity, tint: "violet" },
  ];

  return (
    <div>
      <PageHeader title={m.nav.more} />
      <div className="space-y-5 px-4 pb-6">
        <div className="grid grid-cols-2 gap-3">
          {sections.map((s, i) => (
            <Link key={s.href} href={s.href} className={clsx("tap animate-rise", i === sections.length - 1 && sections.length % 2 === 1 && "col-span-2")} style={{ animationDelay: `${i * 35}ms` }}>
              <Card className="flex items-center gap-3 p-4">
                <IconTile tint={s.tint}>
                  <s.icon className="size-5" />
                </IconTile>
                <span className="font-semibold">{s.label}</span>
              </Card>
            </Link>
          ))}
        </div>

        <section aria-labelledby="settings">
          <h2 id="settings" className="mb-3 px-1 text-[13px] font-bold tracking-wide text-fg-faint uppercase">
            {m.settings.title}
          </h2>
          <Card className="space-y-4 p-4">
            <div>
              <p className="mb-2 text-[13px] font-semibold text-fg-muted">{m.settings.theme}</p>
              <Segmented
                label={m.settings.theme}
                value={theme}
                onChange={setTheme}
                options={[
                  { value: "light", label: m.settings.light },
                  { value: "dark", label: m.settings.dark },
                ]}
              />
            </div>
            <div>
              <p className="mb-2 text-[13px] font-semibold text-fg-muted">{m.settings.language}</p>
              <Segmented<Locale>
                label={m.settings.language}
                value={locale}
                onChange={setLocale}
                options={[
                  { value: "uz", label: "O'zbekcha" },
                  { value: "ru", label: "Русский" },
                  { value: "en", label: "English" },
                ]}
              />
            </div>
          </Card>
        </section>

        {!standalone && (install || ios) && (
          <Card className="flex items-center gap-3 p-4">
            <IconTile tint="blue">
              <Smartphone className="size-5" />
            </IconTile>
            <div className="min-w-0 flex-1">
              <p className="font-semibold">{m.settings.install}</p>
              <p className="text-xs text-fg-faint">{ios && !install ? m.settings.installIos : m.settings.installHint}</p>
            </div>
            {install && (
              <Button size="sm" onClick={() => install.prompt().then(() => setInstall(null))}>
                {m.common.open}
              </Button>
            )}
          </Card>
        )}

        <Card className="divide-y divide-line">
          {email && (
            <div className="px-4 py-3.5">
              <p className="text-xs text-fg-faint">{m.settings.account}</p>
              <p className="truncate font-medium">{email}</p>
            </div>
          )}
          <a href={DASHBOARD_URL} className="flex items-center justify-between px-4 py-3.5 font-medium">
            {m.settings.dashboard} <ExternalLink className="size-4 text-fg-faint" aria-hidden />
          </a>
          <button
            onClick={async () => {
              await logout();
              window.location.replace("/");
            }}
            className="flex w-full items-center gap-2 px-4 py-3.5 text-left font-semibold text-bad"
          >
            <LogOut className="size-4" aria-hidden /> {m.auth.signOut}
          </button>
        </Card>
        <p className="text-center text-[11px] text-fg-ghost">Xosting Panel · v1.0</p>
      </div>
    </div>
  );
}
