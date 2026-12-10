"use client";

import { KeyRound, Plus, Trash2, UploadCloud } from "lucide-react";
import { useState } from "react";
import { PasswordSheet } from "@/components/forms/PasswordSheet";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader, ReadOnlyBanner } from "@/components/shell/PageHeader";
import { Badge, Button, Card, ConfirmSheet, EmptyState, ErrorState, Field, IconButton, IconTile, Input, KeyValue, ListSkeleton, PasswordInput, Sheet } from "@/components/ui";
import { api } from "@/lib/api";
import { passwordProblem } from "@/lib/format";
import { errorText, fieldErrors, useAction, useResource } from "@/lib/hooks";
import { fmt, useI18n } from "@/lib/i18n";
import type { FTPUser, Items } from "@/lib/types";

const FTP_HOST = process.env.NEXT_PUBLIC_FTP_HOST || "ftp.xosting.net";

export default function FTPPage() {
  const { m } = useI18n();
  const { panel, readOnly } = useAccount();
  const users = useResource<Items<FTPUser>>(`${panel}/ftp`);
  const run = useAction();
  const [adding, setAdding] = useState(false);
  const [password, setPassword] = useState<FTPUser | null>(null);
  const [remove, setRemove] = useState<FTPUser | null>(null);

  return (
    <div>
      <PageHeader
        title={m.ftp.title}
        subtitle={m.help.ftp}
        back
        actions={!readOnly && (
          <IconButton label={m.ftp.add} onClick={() => setAdding(true)} className="bg-primary-600 text-white hover:bg-primary-600">
            <Plus className="size-5" />
          </IconButton>
        )}
      />
      {readOnly && <ReadOnlyBanner />}
      <div className="space-y-3 px-4">
        {users.loading && !users.data && <ListSkeleton rows={2} />}
        {users.error ? <ErrorState message={errorText(users.error, m)} onRetry={users.reload} /> : null}
        {users.data?.items.length === 0 && <EmptyState icon={<UploadCloud className="size-7" />} title={m.ftp.empty} hint={m.ftp.emptyHint} action={!readOnly && <Button onClick={() => setAdding(true)}>{m.ftp.add}</Button>} />}
        {users.data && users.data.items.length > 0 && (
          <Card className="divide-y divide-line px-4 py-1">
            <KeyValue label={m.ftp.server} value={FTP_HOST} mono copy />
            <KeyValue label={m.ftp.port} value="21" mono />
          </Card>
        )}
        {users.data?.items.map((u, i) => (
          <Card key={u.name} className="animate-rise p-4" style={{ animationDelay: `${i * 40}ms` }}>
            <div className="flex items-center gap-3">
              <IconTile tint="cyan">
                <UploadCloud className="size-5" />
              </IconTile>
              <div className="min-w-0 flex-1">
                <p className="truncate font-mono font-semibold">{u.name}</p>
                <p className="truncate font-mono text-xs text-fg-faint">{u.home}</p>
              </div>
              <Badge tone={u.active ? "ok" : "neutral"}>{u.active ? m.common.on : m.common.off}</Badge>
            </div>
            {!readOnly && (
              <div className="mt-3 grid grid-cols-2 gap-2">
                <Button size="sm" variant="secondary" icon={<KeyRound className="size-4" />} onClick={() => setPassword(u)}>
                  {m.ftp.changePassword}
                </Button>
                <Button size="sm" variant="secondary" className="text-bad" icon={<Trash2 className="size-4" />} onClick={() => setRemove(u)}>
                  {m.common.delete}
                </Button>
              </div>
            )}
          </Card>
        ))}
      </div>

      {adding && <CreateFTP onClose={() => setAdding(false)} onCreated={users.reload} />}
      {password && (
        <PasswordSheet
          title={m.ftp.changePassword}
          subtitle={password.name}
          onClose={() => setPassword(null)}
          onSubmit={(pw) => run(() => api(`${panel}/ftp/${encodeURIComponent(password.name)}/password`, { method: "POST", body: { password: pw } }), m.ftp.passwordChanged)}
        />
      )}
      <ConfirmSheet
        open={!!remove}
        danger
        onClose={() => setRemove(null)}
        title={m.common.delete}
        message={fmt(m.ftp.deleteConfirm, { name: remove?.name ?? "" })}
        confirmLabel={m.common.delete}
        onConfirm={async () => {
          const r = await run(() => api(`${panel}/ftp/${encodeURIComponent(remove!.name)}`, { method: "DELETE" }));
          if (r.ok) await users.reload();
        }}
      />
    </div>
  );
}

function CreateFTP({ onClose, onCreated }: { onClose: () => void; onCreated: () => Promise<void> }) {
  const { m } = useI18n();
  const { panel } = useAccount();
  const run = useAction();
  const [name, setName] = useState("");
  const [home, setHome] = useState("");
  const [pw, setPw] = useState("");
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  return (
    <Sheet open onClose={onClose} title={m.ftp.add}>
      <form
        className="space-y-4"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const r = await run(() => api(`${panel}/ftp`, { method: "POST", body: { name, home, password: pw } }), m.ftp.created);
          setBusy(false);
          if (r.ok) {
            onClose();
            await onCreated();
          } else setErrors(fieldErrors(r.error));
        }}
      >
        <Field label={m.common.name} error={errors.name}>
          {(id, d) => <Input id={id} aria-describedby={d} value={name} onChange={(e) => setName(e.target.value.toLowerCase())} className="font-mono" placeholder="deploy" maxLength={32} />}
        </Field>
        <Field label={m.ftp.folder} hint={m.ftp.folderHint} error={errors.home}>
          {(id, d) => <Input id={id} aria-describedby={d} value={home} onChange={(e) => setHome(e.target.value)} className="font-mono" placeholder="/www/example.uz" />}
        </Field>
        <Field label={m.common.password} error={errors.password}>
          {(id, d) => <PasswordInput id={id} describedBy={d} value={pw} onChange={setPw} />}
        </Field>
        <Button type="submit" size="lg" className="w-full" loading={busy} disabled={name.length < 2 || !!passwordProblem(pw)}>
          {m.common.create}
        </Button>
      </form>
    </Sheet>
  );
}
