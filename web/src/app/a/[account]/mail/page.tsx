"use client";

import { AtSign, Globe2, KeyRound, Mail, Plus, Trash2 } from "lucide-react";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState } from "react";
import { PasswordSheet } from "@/components/forms/PasswordSheet";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader, ReadOnlyBanner } from "@/components/shell/PageHeader";
import { Badge, Button, Card, ConfirmSheet, CopyButton, EmptyState, ErrorState, Field, IconButton, IconTile, Input, KeyValue, ListSkeleton, PasswordInput, Segmented, Sheet } from "@/components/ui";
import { api } from "@/lib/api";
import { megabytes, passwordProblem } from "@/lib/format";
import { errorText, fieldErrors, useAction, useResource } from "@/lib/hooks";
import { fmt, useI18n } from "@/lib/i18n";
import type { Items, MailDomain, Mailbox } from "@/lib/types";

const MAIL_HOST = process.env.NEXT_PUBLIC_MAIL_HOST || "mail.xosting.net";

function MailPage() {
  const { m } = useI18n();
  const { panel, readOnly } = useAccount();
  const domains = useResource<Items<MailDomain>>(`${panel}/mail/domains`);
  const boxes = useResource<Items<Mailbox>>(`${panel}/mail/boxes`);
  const run = useAction();
  const params = useSearchParams();
  const router = useRouter();
  const [tab, setTab] = useState<"boxes" | "domains">("boxes");
  const [sheet, setSheet] = useState<"box" | "domain" | null>(() => (params.get("new") === "1" && !readOnly ? "box" : null));
  const [password, setPassword] = useState<Mailbox | null>(null);
  const [removeBox, setRemoveBox] = useState<Mailbox | null>(null);
  const [removeDomain, setRemoveDomain] = useState<MailDomain | null>(null);
  const [dns, setDns] = useState<MailDomain | null>(null);

  useEffect(() => {
    if (params.get("new") === "1") router.replace("?");
  }, [params, router]);

  const noDomains = domains.data?.items.length === 0;

  return (
    <div>
      <PageHeader
        title={m.mail.title}
        subtitle={m.help.mail}
        back
        actions={!readOnly && (
          <IconButton label={tab === "boxes" ? m.mail.addBox : m.mail.addDomain} onClick={() => setSheet(tab === "boxes" && !noDomains ? "box" : "domain")} className="bg-primary-600 text-white hover:bg-primary-600">
            <Plus className="size-5" />
          </IconButton>
        )}
      />
      {readOnly && <ReadOnlyBanner />}
      <div className="px-4 pb-3">
        <Segmented
          label={m.mail.title}
          value={tab}
          onChange={setTab}
          options={[
            { value: "boxes", label: m.mail.boxes },
            { value: "domains", label: m.mail.domains },
          ]}
        />
      </div>

      <div className="space-y-3 px-4">
        {tab === "boxes" && (
          <>
            {boxes.loading && !boxes.data && <ListSkeleton rows={3} />}
            {boxes.error ? <ErrorState message={errorText(boxes.error, m)} onRetry={boxes.reload} /> : null}
            {boxes.data?.items.length === 0 &&
              (noDomains ? (
                <EmptyState icon={<Globe2 className="size-7" />} title={m.mail.emptyDomains} hint={m.mail.emptyDomainsHint} action={!readOnly && <Button onClick={() => setSheet("domain")}>{m.mail.addDomain}</Button>} />
              ) : (
                <EmptyState icon={<Mail className="size-7" />} title={m.mail.emptyBoxes} action={!readOnly && <Button onClick={() => setSheet("box")}>{m.mail.addBox}</Button>} />
              ))}
            {boxes.data?.items.map((b, i) => (
              <Card key={b.address} className="animate-rise p-4" style={{ animationDelay: `${i * 40}ms` }}>
                <div className="flex items-center gap-3">
                  <IconTile tint="rose">
                    <AtSign className="size-5" />
                  </IconTile>
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-semibold">{b.address}</p>
                    <p className="text-xs text-fg-faint">
                      {megabytes(b.used_mb)} / {b.quota_mb ? megabytes(b.quota_mb) : m.common.unlimited}
                    </p>
                  </div>
                  <CopyButton value={b.address} />
                </div>
                {b.quota_mb > 0 && (
                  <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-fg/8">
                    <div className="h-full origin-left rounded-full bg-gradient-to-r from-rose-400 to-amber-400" style={{ transform: `scaleX(${Math.min(1, b.used_mb / b.quota_mb)})` }} />
                  </div>
                )}
                {!readOnly && (
                  <div className="mt-3 grid grid-cols-2 gap-2">
                    <Button size="sm" variant="secondary" icon={<KeyRound className="size-4" />} onClick={() => setPassword(b)}>
                      {m.mail.changePassword}
                    </Button>
                    <Button size="sm" variant="secondary" className="text-bad" icon={<Trash2 className="size-4" />} onClick={() => setRemoveBox(b)}>
                      {m.common.delete}
                    </Button>
                  </div>
                )}
              </Card>
            ))}
            {boxes.data && boxes.data.items.length > 0 && (
              <Card className="divide-y divide-line px-4 py-1">
                <p className="pt-3 pb-1 text-[13px] font-bold tracking-wide text-fg-faint uppercase">{m.mail.settings}</p>
                <KeyValue label={m.mail.incoming} value={`${MAIL_HOST} : 993 (SSL)`} mono />
                <KeyValue label={m.mail.outgoing} value={`${MAIL_HOST} : 465 (SSL)`} mono />
                <KeyValue label={m.mail.webmail} value={`https://${MAIL_HOST}/roundcube`} mono copy />
              </Card>
            )}
          </>
        )}

        {tab === "domains" && (
          <>
            {domains.loading && !domains.data && <ListSkeleton rows={2} />}
            {domains.error ? <ErrorState message={errorText(domains.error, m)} onRetry={domains.reload} /> : null}
            {noDomains && <EmptyState icon={<Globe2 className="size-7" />} title={m.mail.emptyDomains} hint={m.mail.emptyDomainsHint} action={!readOnly && <Button onClick={() => setSheet("domain")}>{m.mail.addDomain}</Button>} />}
            {domains.data?.items.map((d) => (
              <Card key={d.name} className="p-4">
                <div className="flex items-center gap-3">
                  <IconTile tint="violet">
                    <Globe2 className="size-5" />
                  </IconTile>
                  <p className="min-w-0 flex-1 truncate font-semibold">{d.name}</p>
                  <Badge tone={d.active ? "ok" : "neutral"}>{d.active ? m.common.on : m.common.off}</Badge>
                </div>
                <div className="mt-3 grid grid-cols-2 gap-2">
                  <Button size="sm" variant="secondary" onClick={() => setDns(d)} disabled={!d.dkim && !d.dmarc}>
                    {m.mail.dns}
                  </Button>
                  {!readOnly && (
                    <Button size="sm" variant="secondary" className="text-bad" icon={<Trash2 className="size-4" />} onClick={() => setRemoveDomain(d)}>
                      {m.common.delete}
                    </Button>
                  )}
                </div>
              </Card>
            ))}
          </>
        )}
      </div>

      {sheet === "domain" && (
        <SimpleCreate
          title={m.mail.addDomain}
          label={m.sites.domain}
          placeholder="example.uz"
          onClose={() => setSheet(null)}
          submit={(name) => api(`${panel}/mail/domains`, { method: "POST", body: { name } })}
          onDone={async () => {
            await domains.reload();
            setTab("domains");
          }}
        />
      )}
      {sheet === "box" && <CreateBox domains={domains.data?.items ?? []} onClose={() => setSheet(null)} onCreated={boxes.reload} />}
      {password && (
        <PasswordSheet
          title={m.mail.changePassword}
          subtitle={password.address}
          onClose={() => setPassword(null)}
          onSubmit={(pw) => run(() => api(`${panel}/mail/boxes/${encodeURIComponent(password.address)}/password`, { method: "POST", body: { password: pw } }), m.mail.passwordChanged)}
        />
      )}
      <Sheet open={!!dns} onClose={() => setDns(null)} title={m.mail.dns}>
        <p className="mb-3 text-[13px] text-fg-faint">{m.mail.dnsHint}</p>
        {[dns?.dkim, dns?.dmarc].filter(Boolean).map((r) => (
          <div key={r} className="mb-2 flex items-start gap-2 rounded-2xl bg-fg/5 p-3">
            <p className="min-w-0 flex-1 font-mono text-[11.5px] break-all">{r}</p>
            <CopyButton value={r!} />
          </div>
        ))}
      </Sheet>
      <ConfirmSheet
        open={!!removeBox}
        danger
        onClose={() => setRemoveBox(null)}
        title={m.common.delete}
        message={fmt(m.mail.deleteBoxConfirm, { name: removeBox?.address ?? "" })}
        confirmLabel={m.common.delete}
        onConfirm={async () => {
          const r = await run(() => api(`${panel}/mail/boxes/${encodeURIComponent(removeBox!.address)}`, { method: "DELETE" }));
          if (r.ok) await boxes.reload();
        }}
      />
      <ConfirmSheet
        open={!!removeDomain}
        danger
        onClose={() => setRemoveDomain(null)}
        title={m.common.delete}
        message={fmt(m.mail.deleteDomainConfirm, { name: removeDomain?.name ?? "" })}
        confirmLabel={m.common.delete}
        onConfirm={async () => {
          const r = await run(() => api(`${panel}/mail/domains/${encodeURIComponent(removeDomain!.name)}`, { method: "DELETE" }));
          if (r.ok) await Promise.all([domains.reload(), boxes.reload()]);
        }}
      />
    </div>
  );
}

function SimpleCreate({ title, label, placeholder, onClose, submit, onDone }: { title: string; label: string; placeholder: string; onClose: () => void; submit: (v: string) => Promise<unknown>; onDone: () => Promise<void> }) {
  const { m } = useI18n();
  const run = useAction();
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  return (
    <Sheet open onClose={onClose} title={title}>
      <form
        className="space-y-5"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const r = await run(() => submit(value.trim()), m.mail.created);
          setBusy(false);
          if (r.ok) {
            onClose();
            await onDone();
          } else setErrors(fieldErrors(r.error));
        }}
      >
        <Field label={label} error={errors.name}>
          {(id, d) => <Input id={id} aria-describedby={d} inputMode="url" value={value} placeholder={placeholder} onChange={(e) => setValue(e.target.value.toLowerCase())} />}
        </Field>
        <Button type="submit" size="lg" className="w-full" loading={busy} disabled={value.trim().length < 3}>
          {m.common.create}
        </Button>
      </form>
    </Sheet>
  );
}

function CreateBox({ domains, onClose, onCreated }: { domains: MailDomain[]; onClose: () => void; onCreated: () => Promise<void> }) {
  const { m } = useI18n();
  const { panel } = useAccount();
  const run = useAction();
  const [local, setLocal] = useState("");
  const [domain, setDomain] = useState(domains[0]?.name ?? "");
  const [pw, setPw] = useState("");
  const [quota, setQuota] = useState("0");
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  return (
    <Sheet open onClose={onClose} title={m.mail.addBox}>
      <form
        className="space-y-4"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const r = await run(() => api(`${panel}/mail/boxes`, { method: "POST", body: { address: `${local}@${domain}`, password: pw, quota_mb: Number(quota) || 0 } }), m.mail.created);
          setBusy(false);
          if (r.ok) {
            onClose();
            await onCreated();
          } else setErrors(fieldErrors(r.error));
        }}
      >
        <Field label={m.mail.address} error={errors.address}>
          {(id, d) => (
            <div className="flex items-center gap-2">
              <Input id={id} aria-describedby={d} value={local} onChange={(e) => setLocal(e.target.value.toLowerCase().replace(/[^a-z0-9._-]/g, ""))} placeholder="info" className="flex-1" />
              <span className="text-fg-faint">@</span>
              <select value={domain} onChange={(e) => setDomain(e.target.value)} aria-label={m.sites.domain} className="h-12 max-w-[50%] rounded-2xl border border-line-strong bg-surface px-3 text-[14px]">
                {domains.map((d) => (
                  <option key={d.name}>{d.name}</option>
                ))}
              </select>
            </div>
          )}
        </Field>
        <Field label={m.common.password} error={errors.password}>
          {(id, d) => <PasswordInput id={id} describedBy={d} value={pw} onChange={setPw} />}
        </Field>
        <Field label={m.mail.quota} hint={m.mail.quotaHint} error={errors.quota_mb}>
          {(id, d) => <Input id={id} aria-describedby={d} inputMode="numeric" value={quota} onChange={(e) => setQuota(e.target.value.replace(/\D/g, ""))} />}
        </Field>
        <Button type="submit" size="lg" className="w-full" loading={busy} disabled={!local || !domain || !!passwordProblem(pw)}>
          {m.common.create}
        </Button>
      </form>
    </Sheet>
  );
}

export default function Page() {
  return (
    <Suspense>
      <MailPage />
    </Suspense>
  );
}
