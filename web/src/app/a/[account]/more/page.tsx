"use client";

import { Activity, ChevronRight, Clock, Database, ExternalLink, LifeBuoy, LockKeyhole, LogOut, Mail, Smartphone, Table2, UploadCloud, Webhook } from "lucide-react";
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
type Item = { href: string; label: string; hint: string; icon: React.ComponentType<{ className?: string }>; tint: Tint };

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

  // grouped by what people want to do, each entry explained in one line
  const groups: { title: string; items: Item[] }[] = [
    {
      title: m.more.groups.web,
      items: [{ href: `${base}/ssl`, label: m.nav.ssl, hint: m.more.desc.ssl, icon: LockKeyhole, tint: "emerald" }],
    },
    {
      title: m.more.groups.data,
      items: [
        { href: `${base}/databases`, label: m.nav.databases, hint: m.more.desc.databases, icon: Database, tint: "cyan" },
        { href: `${base}/databases?pma=1`, label: m.db.phpmyadmin, hint: m.more.desc.phpmyadmin, icon: Table2, tint: "amber" },
      ],
    },
    {
      title: m.more.groups.mail,
      items: [
        { href: `${base}/mail`, label: m.nav.mail, hint: m.more.desc.mail, icon: Mail, tint: "rose" },
        { href: `${base}/ftp`, label: m.nav.ftp, hint: m.more.desc.ftp, icon: UploadCloud, tint: "blue" },
      ],
    },
    {
      title: m.more.groups.auto,
      items: [
        { href: `${base}/cron`, label: m.nav.cron, hint: m.more.desc.cron, icon: Clock, tint: "amber" },
        { href: `${base}/webhook`, label: m.nav.webhook, hint: m.more.desc.webhook, icon: Webhook, tint: "blue" },
      ],
    },
    {
      title: m.more.groups.history,
      items: [{ href: `${base}/activity`, label: m.nav.activity, hint: m.more.desc.activity, icon: Activity, tint: "violet" }],
    },
  ];

  return (
    <div>
      <PageHeader title={m.nav.more} subtitle={m.help.more} />
      <div className="space-y-6 px-4 pb-6">
        {groups.map((g, gi) => (
          <section key={g.title} aria-label={g.title} className="animate-rise" style={{ animationDelay: `${gi * 40}ms` }}>
            <h2 className="mb-2 px-1 text-[13px] font-bold tracking-wide text-fg-faint uppercase">{g.title}</h2>
            <Card className="divide-y divide-line overflow-hidden">
              {g.items.map((s) => (
                <Link key={s.href} href={s.href} className="tap flex items-center gap-3.5 px-4 py-3.5">
                  <IconTile tint={s.tint}>
                    <s.icon className="size-5" />
                  </IconTile>
                  <span className="min-w-0 flex-1">
                    <span className="block text-[15.5px] font-semibold">{s.label}</span>
                    <span className="block text-[13px] leading-snug text-fg-faint">{s.hint}</span>
                  </span>
                  <ChevronRight className="size-5 shrink-0 text-fg-ghost" aria-hidden />
                </Link>
              ))}
            </Card>
          </section>
        ))}

        <a href={`${DASHBOARD_URL}/dashboard/support`} className="tap block">
          <Card className="flex items-center gap-3.5 p-4">
            <IconTile tint="violet">
              <LifeBuoy className="size-5" />
            </IconTile>
            <span className="min-w-0 flex-1">
              <span className="block text-[15.5px] font-semibold">{m.more.help}</span>
              <span className="block text-[13px] leading-snug text-fg-faint">{m.more.helpHint}</span>
            </span>
            <span className="shrink-0 text-[14px] font-semibold text-primary-600 dark:text-primary-400">{m.more.helpAction}</span>
          </Card>
        </a>

        <section aria-labelledby="settings">
          <h2 id="settings" className="mb-2 px-1 text-[13px] font-bold tracking-wide text-fg-faint uppercase">
            {m.settings.title}
          </h2>
          <Card className="space-y-4 p-4">
            <div>
              <p className="mb-2 text-[14px] font-semibold text-fg-muted">{m.settings.theme}</p>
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
              <p className="mb-2 text-[14px] font-semibold text-fg-muted">{m.settings.language}</p>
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
              <p className="text-[13px] text-fg-faint">{ios && !install ? m.settings.installIos : m.settings.installHint}</p>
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
              <p className="text-[13px] text-fg-faint">{m.settings.account}</p>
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
        <p className="text-center text-[12px] text-fg-ghost">xosting.net · Mobil panel v2.0</p>
      </div>
    </div>
  );
}
