"use client";

import { Database as DbIcon, ExternalLink, KeyRound, Plus, Trash2 } from "lucide-react";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState } from "react";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader, ReadOnlyBanner } from "@/components/shell/PageHeader";
import { Badge, Button, Card, ConfirmSheet, EmptyState, ErrorState, Field, IconButton, IconTile, Input, KeyValue, ListSkeleton, PasswordInput, Sheet, useToast } from "@/components/ui";
import { api } from "@/lib/api";
import { megabytes, passwordProblem } from "@/lib/format";
import { errorText, fieldErrors, useAction, useResource } from "@/lib/hooks";
import { fmt, useI18n } from "@/lib/i18n";
import type { Database, Items } from "@/lib/types";
import { PasswordSheet } from "@/components/forms/PasswordSheet";

type Created = { name: string; user: string; host: string; password: string };

function Databases() {
  const { m } = useI18n();
  const { panel, readOnly } = useAccount();
  const dbs = useResource<Items<Database>>(`${panel}/databases`);
  const run = useAction();
  const params = useSearchParams();
  const router = useRouter();
  const [adding, setAdding] = useState(() => params.get("new") === "1" && !readOnly);
  const [created, setCreated] = useState<Created | null>(null);
  const [password, setPassword] = useState<Database | null>(null);
  const [remove, setRemove] = useState<Database | null>(null);

  const toast = useToast();
  const [opening, setOpening] = useState<string | null>(null);

  useEffect(() => {
    if (params.get("new") === "1") router.replace("?");
    if (params.get("dbadmin") === "failed") {
      toast(m.db.phpmyadminFailed, "bad");
      router.replace("?");
    }
  }, [params, router, toast, m]);

  // phpMyAdmin opens in a new tab through a one-time link: the panel signs in on
  // the server, so the database password never reaches the phone. The tab is
  // opened before the request so that browsers do not treat it as a pop-up.
  async function openAdmin(d: Database) {
    setOpening(d.name);
    const tab = window.open("", "_blank");
    const r = await run(() => api<{ url: string }>(`${panel}/databases/${encodeURIComponent(d.name)}/phpmyadmin`, { method: "POST" }));
    setOpening(null);
    if (!r.ok) {
      tab?.close();
      return;
    }
    if (tab && !tab.closed) tab.location.href = r.value.url;
    else window.location.assign(r.value.url);
  }

  return (
    <div>
      <PageHeader
        title={m.db.title}
        subtitle={m.help.databases}
        back
        actions={!readOnly && (
          <IconButton label={m.db.add} onClick={() => setAdding(true)} className="bg-primary-600 text-white hover:bg-primary-600">
            <Plus className="size-5" />
          </IconButton>
        )}
      />
      {readOnly && <ReadOnlyBanner />}
      <div className="px-4">
        {dbs.loading && !dbs.data && <ListSkeleton rows={3} />}
        {dbs.error ? <ErrorState message={errorText(dbs.error, m)} onRetry={dbs.reload} /> : null}
        {dbs.data?.items.length === 0 && <EmptyState icon={<DbIcon className="size-7" />} title={m.db.empty} hint={m.db.emptyHint} action={!readOnly && <Button onClick={() => setAdding(true)}>{m.db.add}</Button>} />}
        <ul className="space-y-3">
          {dbs.data?.items.map((d, i) => (
            <li key={d.name} className="animate-rise" style={{ animationDelay: `${i * 40}ms` }}>
              <Card className="p-4">
                <div className="flex items-center gap-3">
                  <IconTile tint="emerald">
                    <DbIcon className="size-5" />
                  </IconTile>
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-mono text-[15px] font-semibold">{d.name}</p>
                    <div className="mt-1 flex flex-wrap gap-1.5">
                      <Badge>{d.server}</Badge>
                      <Badge>{megabytes(d.size_mb)}</Badge>
                    </div>
                  </div>
                </div>
                {!readOnly && d.server === "MySQL" && (
                  <Button
                    size="sm"
                    className="mt-3 w-full"
                    icon={<ExternalLink className="size-4" />}
                    loading={opening === d.name}
                    onClick={() => openAdmin(d)}
                    aria-label={`${m.db.phpmyadmin}: ${m.db.phpmyadminHint}`}
                  >
                    {m.db.phpmyadmin}
                  </Button>
                )}
                {!readOnly && (
                  <div className="mt-2 grid grid-cols-2 gap-2">
                    <Button size="sm" variant="secondary" icon={<KeyRound className="size-4" />} onClick={() => setPassword(d)}>
                      {m.db.changePassword}
                    </Button>
                    <Button size="sm" variant="secondary" className="text-bad" icon={<Trash2 className="size-4" />} onClick={() => setRemove(d)}>
                      {m.common.delete}
                    </Button>
                  </div>
                )}
              </Card>
            </li>
          ))}
        </ul>
      </div>

      {adding && (
        <CreateDb
          onClose={() => setAdding(false)}
          onCreated={async (c) => {
            setAdding(false);
            setCreated(c);
            await dbs.reload();
          }}
        />
      )}

      <Sheet open={!!created} onClose={() => setCreated(null)} title={m.db.created}>
        {created && (
          <>
            <p className="mb-3 rounded-2xl bg-tint-amber px-3.5 py-2.5 text-[13px] font-medium text-ink-amber">{m.db.saveCredentials}</p>
            <div className="divide-y divide-line">
              <KeyValue label={m.db.host} value={created.host} mono copy />
              <KeyValue label={m.db.name} value={created.name} mono copy />
              <KeyValue label={m.db.user} value={created.user} mono copy />
              <KeyValue label={m.common.password} value={created.password} mono copy />
            </div>
            <Button size="lg" className="mt-4 w-full" onClick={() => setCreated(null)}>
              {m.common.done}
            </Button>
          </>
        )}
      </Sheet>

      {password && (
        <PasswordSheet
          title={m.db.changePassword}
          subtitle={password.name}
          onClose={() => setPassword(null)}
          onSubmit={(pw) => run(() => api(`${panel}/databases/${encodeURIComponent(password.name)}/password`, { method: "POST", body: { password: pw } }), m.db.passwordChanged)}
        />
      )}

      <ConfirmSheet
        open={!!remove}
        danger
        onClose={() => setRemove(null)}
        title={m.common.delete}
        message={fmt(m.db.deleteConfirm, { name: remove?.name ?? "" })}
        confirmLabel={m.common.delete}
        onConfirm={async () => {
          const r = await run(() => api(`${panel}/databases/${encodeURIComponent(remove!.name)}`, { method: "DELETE" }));
          if (r.ok) await dbs.reload();
        }}
      />
    </div>
  );
}

function CreateDb({ onClose, onCreated }: { onClose: () => void; onCreated: (c: Created) => Promise<void> }) {
  const { m } = useI18n();
  const { panel, account } = useAccount();
  const run = useAction();
  const [name, setName] = useState("");
  const [user, setUser] = useState("");
  const [pw, setPw] = useState("");
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const prefix = `${account.panel_username}_`;
  return (
    <Sheet open onClose={onClose} title={m.db.add}>
      <form
        className="space-y-4"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const r = await run(() =>
            api<{ name: string; user: string; host: string }>(`${panel}/databases`, { method: "POST", body: { name, user: user || undefined, password: pw } })
          );
          setBusy(false);
          if (r.ok) await onCreated({ ...r.value, password: pw });
          else setErrors(fieldErrors(r.error));
        }}
      >
        <Field label={m.db.name} error={errors.name}>
          {(id, d) => (
            <div className="flex items-center rounded-2xl border border-line-strong bg-surface focus-within:border-primary-500 focus-within:ring-4 focus-within:ring-primary-500/15">
              <span className="pl-4 font-mono text-[13px] text-fg-faint">{prefix}</span>
              <input id={id} aria-describedby={d} value={name} onChange={(e) => setName(e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, ""))} maxLength={16} className="h-12 min-w-0 flex-1 bg-transparent pr-4 font-mono text-[15px] outline-none" placeholder="shop" autoCapitalize="none" />
            </div>
          )}
        </Field>
        <Field label={m.db.user} hint={m.db.userHint} error={errors.user}>
          {(id, d) => <Input id={id} aria-describedby={d} value={user} onChange={(e) => setUser(e.target.value.toLowerCase().replace(/[^a-z0-9_]/g, ""))} maxLength={16} className="font-mono" placeholder={name || "shop"} />}
        </Field>
        <Field label={m.common.password} error={errors.password}>
          {(id, d) => <PasswordInput id={id} describedBy={d} value={pw} onChange={setPw} />}
        </Field>
        <Button type="submit" size="lg" className="w-full" loading={busy} disabled={!name || !!passwordProblem(pw)}>
          {m.common.create}
        </Button>
      </form>
    </Sheet>
  );
}

export default function Page() {
  return (
    <Suspense>
      <Databases />
    </Suspense>
  );
}
