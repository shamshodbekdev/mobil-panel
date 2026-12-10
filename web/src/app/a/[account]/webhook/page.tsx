"use client";

import clsx from "clsx";
import { AlertTriangle, Bot, Eye, EyeOff, Link as LinkIcon, RefreshCw, ShieldCheck, Trash2, Webhook } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader } from "@/components/shell/PageHeader";
import { Button, Card, ConfirmSheet, CopyButton, Field, IconButton, IconTile, Input, KeyValue, Skeleton, Toggle, useToast } from "@/components/ui";
import { dateTime } from "@/lib/format";
import { useResource } from "@/lib/hooks";
import { fmt, useI18n } from "@/lib/i18n";
import {
  type BotInfo,
  TelegramError,
  type WebhookInfo,
  callBot,
  generateSecret,
  normalizeToken,
  siteWebhookUrl,
  validToken,
  webhookUrlProblem,
} from "@/lib/telegram";
import type { Items, Site } from "@/lib/types";

type Connected = { token: string; bot: BotInfo; info: WebhookInfo };

export default function WebhookPage() {
  const { m } = useI18n();
  // the token lives in this component's memory only: leaving the page forgets it
  const [connected, setConnected] = useState<Connected | null>(null);

  return (
    <div>
      <PageHeader title={m.webhook.title} subtitle={m.help.webhook} back />
      <div className="space-y-4 px-4 pb-6">
        {connected ? (
          <Connected value={connected} onChange={setConnected} onDisconnect={() => setConnected(null)} />
        ) : (
          <Connect onConnected={setConnected} />
        )}
      </div>
    </div>
  );
}

function useTelegramErrors() {
  const { m } = useI18n();
  return (e: unknown) => {
    if (e instanceof TelegramError) {
      if (e.code === 0) return m.webhook.network;
      if (e.code === 401 || e.code === 404) return m.webhook.unauthorized;
      return e.message;
    }
    return m.errors.generic;
  };
}

function Connect({ onConnected }: { onConnected: (c: Connected) => void }) {
  const { m } = useI18n();
  const explain = useTelegramErrors();
  const [raw, setRaw] = useState("");
  const [visible, setVisible] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const token = normalizeToken(raw);

  return (
    <>
      <Card className="animate-rise flex items-start gap-3 p-4">
        <IconTile tint="cyan">
          <Webhook className="size-5" />
        </IconTile>
        <p className="text-[13.5px] leading-relaxed text-fg-muted">{m.webhook.intro}</p>
      </Card>
      <Card className="animate-rise p-4" style={{ animationDelay: "40ms" }}>
        <form
          className="space-y-4"
          onSubmit={async (e) => {
            e.preventDefault();
            if (!validToken(token)) return setError(m.webhook.invalidToken);
            setBusy(true);
            setError(undefined);
            try {
              const [bot, info] = await Promise.all([callBot<BotInfo>(token, "getMe"), callBot<WebhookInfo>(token, "getWebhookInfo")]);
              onConnected({ token, bot, info });
            } catch (err) {
              setError(explain(err));
            } finally {
              setBusy(false);
            }
          }}
        >
          <Field label={m.webhook.token} hint={m.webhook.tokenHint} error={error}>
            {(id, d) => (
              <div className="relative">
                <Input
                  id={id}
                  aria-describedby={d}
                  type={visible ? "text" : "password"}
                  value={raw}
                  onChange={(e) => (setRaw(e.target.value), setError(undefined))}
                  placeholder="123456789:AA…"
                  className="pr-12 font-mono"
                  autoComplete="off"
                />
                <IconButton label={visible ? m.webhook.hide : m.webhook.show} onClick={() => setVisible((v) => !v)} className="absolute top-1/2 right-1 -translate-y-1/2">
                  {visible ? <EyeOff className="size-5" /> : <Eye className="size-5" />}
                </IconButton>
              </div>
            )}
          </Field>
          <p className="flex gap-2 rounded-2xl bg-tint-emerald px-3.5 py-2.5 text-[12.5px] font-medium text-ink-emerald">
            <ShieldCheck className="mt-0.5 size-4 shrink-0" aria-hidden /> {m.webhook.tokenSafe}
          </p>
          <Button type="submit" size="lg" className="w-full" loading={busy} disabled={!token} icon={<Bot className="size-5" />}>
            {m.webhook.check}
          </Button>
        </form>
      </Card>
    </>
  );
}

function Connected({ value, onChange, onDisconnect }: { value: Connected; onChange: (c: Connected) => void; onDisconnect: () => void }) {
  const { m, locale } = useI18n();
  const toast = useToast();
  const explain = useTelegramErrors();
  const [refreshing, setRefreshing] = useState(false);
  const [removing, setRemoving] = useState(false);
  const { token, bot, info } = value;

  const refresh = async () => {
    setRefreshing(true);
    try {
      onChange({ ...value, info: await callBot<WebhookInfo>(token, "getWebhookInfo") });
    } catch (e) {
      toast(explain(e), "bad");
    } finally {
      setRefreshing(false);
    }
  };

  return (
    <>
      <Card className="animate-rise flex items-center gap-3 p-4">
        <IconTile tint="blue">
          <Bot className="size-5" />
        </IconTile>
        <div className="min-w-0 flex-1">
          <p className="truncate font-semibold">{bot.first_name}</p>
          <p className="truncate text-[13px] text-fg-faint">@{bot.username}</p>
        </div>
        <Button size="sm" variant="ghost" onClick={onDisconnect}>
          {m.common.close}
        </Button>
      </Card>

      <section aria-labelledby="wh-current">
        <div className="mb-2 flex items-center justify-between px-1">
          <h2 id="wh-current" className="text-[13px] font-bold tracking-wide text-fg-faint uppercase">
            {m.webhook.current}
          </h2>
          <IconButton label={m.webhook.refresh} onClick={refresh} disabled={refreshing}>
            <RefreshCw className={clsx("size-4", refreshing && "animate-spin")} />
          </IconButton>
        </div>
        <Card className="animate-rise px-4 py-1" style={{ animationDelay: "40ms" }}>
          {info.url ? (
            <div className="divide-y divide-line">
              <KeyValue label={m.webhook.url} value={info.url} mono copy />
              <KeyValue label={m.webhook.pending} value={String(info.pending_update_count)} />
              {info.last_error_message && (
                <div className="py-2.5">
                  <p className="text-xs text-fg-faint">
                    {m.webhook.lastError}
                    {info.last_error_date ? ` · ${dateTime(new Date(info.last_error_date * 1000).toISOString(), locale)}` : ""}
                  </p>
                  <p className="mt-0.5 flex gap-1.5 text-[13px] font-medium text-bad">
                    <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden /> {info.last_error_message}
                  </p>
                </div>
              )}
              <div className="py-3">
                <Button size="sm" variant="secondary" className="w-full text-bad" icon={<Trash2 className="size-4" />} onClick={() => setRemoving(true)}>
                  {m.webhook.remove}
                </Button>
              </div>
            </div>
          ) : (
            <p className="py-3 text-[13.5px] text-fg-muted">{m.webhook.notSet}</p>
          )}
        </Card>
      </section>

      <SetWebhook
        token={token}
        onDone={async () => {
          toast(m.webhook.setDone);
          await refresh();
        }}
      />

      <ConfirmSheet
        open={removing}
        danger
        onClose={() => setRemoving(false)}
        title={m.webhook.remove}
        message={fmt(m.webhook.removeConfirm, { name: bot.username })}
        confirmLabel={m.common.delete}
        onConfirm={async () => {
          try {
            await callBot(token, "deleteWebhook", { drop_pending_updates: false });
            toast(m.webhook.removeDone);
            await refresh();
          } catch (e) {
            toast(explain(e), "bad");
          }
        }}
      />
    </>
  );
}

function SetWebhook({ token, onDone }: { token: string; onDone: () => Promise<void> }) {
  const { m } = useI18n();
  const { panel, account } = useAccount();
  const toast = useToast();
  const explain = useTelegramErrors();
  const sites = useResource<Items<Site>>(`${panel}/sites`);
  const active = sites.data?.items.filter((s) => s.active) ?? [];

  const [picked, setPicked] = useState<string>();
  const [other, setOther] = useState(false);
  const [path, setPath] = useState("/bot.php");
  const [custom, setCustom] = useState("https://");
  const [drop, setDrop] = useState(false);
  const [secret, setSecret] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const useOther = other || (sites.data !== undefined && active.length === 0);
  const site = active.find((s) => s.name === picked) ?? active[0];
  const url = useOther ? custom.trim() : site ? siteWebhookUrl(site.name, path) : "";
  const problem = url ? webhookUrlProblem(url) : "format";
  const noSsl = !useOther && site !== undefined && !site.ssl;

  return (
    <section aria-labelledby="wh-set">
      <h2 id="wh-set" className="mb-2 px-1 text-[13px] font-bold tracking-wide text-fg-faint uppercase">
        {m.webhook.set}
      </h2>
      <Card className="animate-rise space-y-4 p-4" style={{ animationDelay: "80ms" }}>
        <div>
          <p className="mb-2 text-[13px] font-semibold text-fg-muted">{m.webhook.site}</p>
          {sites.loading && !sites.data && <Skeleton className="h-10 w-2/3" />}
          {sites.data && active.length === 0 && <p className="mb-2 text-[13px] text-fg-faint">{m.webhook.noSites}</p>}
          <div className="flex flex-wrap gap-2">
            {active.map((s) => (
              <button
                key={s.name}
                type="button"
                aria-pressed={!useOther && site?.name === s.name}
                onClick={() => (setOther(false), setPicked(s.name))}
                className="tap flex max-w-full items-center gap-1.5 rounded-full border border-line-strong px-3.5 py-2 text-[13px] font-semibold aria-pressed:border-transparent aria-pressed:bg-primary-600 aria-pressed:text-white"
              >
                <span className="truncate">{s.name}</span>
                {!s.ssl && <AlertTriangle className="size-3.5 shrink-0 text-warn" aria-label={m.webhook.noSsl} />}
              </button>
            ))}
            {active.length > 0 && (
              <button
                type="button"
                aria-pressed={other}
                onClick={() => setOther(true)}
                className="tap rounded-full border border-line-strong px-3.5 py-2 text-[13px] font-semibold aria-pressed:border-transparent aria-pressed:bg-primary-600 aria-pressed:text-white"
              >
                {m.webhook.otherUrl}
              </button>
            )}
          </div>
        </div>

        {useOther ? (
          <Field label={m.webhook.url} error={custom.length > 8 && problem ? m.webhook.urlProblems[problem] : undefined}>
            {(id, d) => <Input id={id} aria-describedby={d} inputMode="url" value={custom} onChange={(e) => setCustom(e.target.value)} className="font-mono" placeholder="https://example.uz/bot.php" />}
          </Field>
        ) : (
          site && (
            <>
              {noSsl && (
                <div className="rounded-2xl bg-tint-amber px-3.5 py-3 text-[13px] text-ink-amber">
                  <p className="font-medium">{m.webhook.noSsl}</p>
                  <Link href={`/a/${account.id}/sites/${encodeURIComponent(site.name)}`} className="mt-1 inline-block font-bold underline underline-offset-4">
                    {m.webhook.getSsl}
                  </Link>
                </div>
              )}
              <Field label={m.webhook.path} hint={m.webhook.pathHint}>
                {(id, d) => <Input id={id} aria-describedby={d} value={path} onChange={(e) => setPath(e.target.value.replace(/\s/g, ""))} className="font-mono" placeholder="/bot.php" />}
              </Field>
            </>
          )
        )}

        {url && !problem && (
          <div className="rounded-2xl bg-fg/5 p-3">
            <p className="text-xs text-fg-faint">{m.webhook.preview}</p>
            <p className="mt-0.5 flex items-start gap-1.5 font-mono text-[12.5px] break-all">
              <LinkIcon className="mt-0.5 size-3.5 shrink-0 text-fg-faint" aria-hidden /> {url}
            </p>
          </div>
        )}

        <div className="divide-y divide-line border-y border-line">
          <Toggle label={m.webhook.dropPending} hint={m.webhook.dropPendingHint} checked={drop} onChange={setDrop} />
          <Toggle label={m.webhook.secret} hint={m.webhook.secretHint} checked={secret !== null} onChange={(on) => setSecret(on ? generateSecret() : null)} />
          {secret && (
            <div className="flex items-center gap-2 py-3">
              <p className="min-w-0 flex-1 font-mono text-[12.5px] break-all">{secret}</p>
              <CopyButton value={secret} />
            </div>
          )}
        </div>

        <Button
          size="lg"
          className="w-full"
          loading={busy}
          disabled={!!problem || noSsl}
          icon={<Webhook className="size-5" />}
          onClick={async () => {
            setBusy(true);
            try {
              await callBot(token, "setWebhook", { url, drop_pending_updates: drop, ...(secret ? { secret_token: secret } : {}) });
              await onDone();
            } catch (e) {
              toast(explain(e), "bad");
            } finally {
              setBusy(false);
            }
          }}
        >
          {m.webhook.setButton}
        </Button>
      </Card>
    </section>
  );
}
