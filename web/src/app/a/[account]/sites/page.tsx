"use client";

import { ChevronRight, Globe, Lock, LockOpen, Plus } from "lucide-react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState } from "react";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader, ReadOnlyBanner } from "@/components/shell/PageHeader";
import { Badge, Button, Card, EmptyState, ErrorState, Field, IconButton, IconTile, Input, ListSkeleton, Sheet } from "@/components/ui";
import { api } from "@/lib/api";
import { errorText, fieldErrors, useAction, useResource } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Items, Site } from "@/lib/types";

function Sites() {
  const { m } = useI18n();
  const { panel, account, readOnly } = useAccount();
  const sites = useResource<Items<Site>>(`${panel}/sites`);
  const params = useSearchParams();
  const router = useRouter();
  const [adding, setAdding] = useState(() => params.get("new") === "1" && !readOnly);

  useEffect(() => {
    if (params.get("new") === "1") router.replace("?");
  }, [params, router]);

  return (
    <div>
      <PageHeader
        title={m.sites.title}
        subtitle={m.help.sites}
        actions={
          !readOnly && (
            <IconButton label={m.sites.add} onClick={() => setAdding(true)} className="bg-primary-600 text-white hover:bg-primary-600">
              <Plus className="size-5" />
            </IconButton>
          )
        }
      />
      {readOnly && <ReadOnlyBanner />}
      <div className="px-4">
        {sites.loading && !sites.data && <ListSkeleton rows={3} />}
        {sites.error ? <ErrorState message={errorText(sites.error, m)} onRetry={sites.reload} /> : null}
        {sites.data?.items.length === 0 && (
          <EmptyState icon={<Globe className="size-7" />} title={m.sites.empty} hint={m.sites.emptyHint} action={!readOnly && <Button onClick={() => setAdding(true)}>{m.sites.add}</Button>} />
        )}
        <ul className="space-y-3">
          {sites.data?.items.map((s, i) => (
            <li key={s.name} className="animate-rise" style={{ animationDelay: `${i * 40}ms` }}>
              <Link href={`/a/${account.id}/sites/${encodeURIComponent(s.name)}`} className="tap block">
                <Card className="flex items-center gap-3.5 p-4">
                  <IconTile tint={s.active ? "violet" : "rose"}>
                    <Globe className="size-5" />
                  </IconTile>
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-semibold">{s.name}</p>
                    <div className="mt-1 flex flex-wrap items-center gap-1.5">
                      <Badge tone={s.ssl ? "ok" : "warn"}>
                        {s.ssl ? <Lock className="size-3" aria-hidden /> : <LockOpen className="size-3" aria-hidden />}
                        {s.ssl ? "HTTPS" : "HTTP"}
                      </Badge>
                      {s.php_version && <Badge>PHP {s.php_version.split(" ")[0]}</Badge>}
                      {!s.active && <Badge tone="bad">{m.sites.disabled}</Badge>}
                    </div>
                  </div>
                  <ChevronRight className="size-5 text-fg-ghost" aria-hidden />
                </Card>
              </Link>
            </li>
          ))}
        </ul>
      </div>
      {adding && <AddSite onClose={() => setAdding(false)} onAdded={sites.reload} />}
    </div>
  );
}

function AddSite({ onClose, onAdded }: { onClose: () => void; onAdded: () => Promise<void> }) {
  const { m } = useI18n();
  const { panel } = useAccount();
  const run = useAction();
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  return (
    <Sheet open onClose={onClose} title={m.sites.add}>
      <form
        className="space-y-5"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const r = await run(() => api(`${panel}/sites`, { method: "POST", body: { name: name.trim() } }), m.sites.updated);
          setBusy(false);
          if (r.ok) {
            onClose();
            await onAdded();
          } else setErrors(fieldErrors(r.error));
        }}
      >
        <Field label={m.sites.domain} hint={m.sites.domainHint} error={errors.name}>
          {(id, d) => <Input id={id} aria-describedby={d} inputMode="url" placeholder="example.uz" value={name} onChange={(e) => setName(e.target.value.toLowerCase())} aria-invalid={!!errors.name} />}
        </Field>
        <Button type="submit" size="lg" className="w-full" loading={busy} disabled={name.trim().length < 3}>
          {m.common.create}
        </Button>
      </form>
    </Sheet>
  );
}

export default function Page() {
  return (
    <Suspense>
      <Sites />
    </Suspense>
  );
}
