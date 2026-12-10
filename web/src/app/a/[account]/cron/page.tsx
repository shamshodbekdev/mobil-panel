"use client";

import clsx from "clsx";
import { Clock, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader, ReadOnlyBanner } from "@/components/shell/PageHeader";
import { Button, Card, ConfirmSheet, EmptyState, ErrorState, Field, IconButton, IconTile, Input, ListSkeleton, Sheet, Toggle } from "@/components/ui";
import { api } from "@/lib/api";
import { cronPresets, validSchedule } from "@/lib/format";
import { errorText, fieldErrors, useAction, useResource } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { CronJob, Items } from "@/lib/types";

export default function CronPage() {
  const { m } = useI18n();
  const { panel, readOnly } = useAccount();
  const jobs = useResource<Items<CronJob>>(`${panel}/cron`);
  const run = useAction();
  const [adding, setAdding] = useState(false);
  const [remove, setRemove] = useState<CronJob | null>(null);

  const describe = (schedule: string) => {
    const p = cronPresets.find((x) => x.schedule === schedule);
    return p ? m.cron.presets[p.key] : schedule;
  };

  return (
    <div>
      <PageHeader
        title={m.cron.title}
        subtitle={m.help.cron}
        back
        actions={!readOnly && (
          <IconButton label={m.cron.add} onClick={() => setAdding(true)} className="bg-primary-600 text-white hover:bg-primary-600">
            <Plus className="size-5" />
          </IconButton>
        )}
      />
      {readOnly && <ReadOnlyBanner />}
      <div className="space-y-3 px-4">
        {jobs.loading && !jobs.data && <ListSkeleton rows={3} />}
        {jobs.error ? <ErrorState message={errorText(jobs.error, m)} onRetry={jobs.reload} /> : null}
        {jobs.data?.items.length === 0 && <EmptyState icon={<Clock className="size-7" />} title={m.cron.empty} hint={m.cron.emptyHint} action={!readOnly && <Button onClick={() => setAdding(true)}>{m.cron.add}</Button>} />}
        {jobs.data?.items.map((j, i) => (
          <Card key={j.id} className={clsx("animate-rise p-4", !j.active && "opacity-70")} style={{ animationDelay: `${i * 40}ms` }}>
            <div className="flex items-start gap-3">
              <IconTile tint="amber">
                <Clock className="size-5" />
              </IconTile>
              <div className="min-w-0 flex-1">
                <p className="font-semibold">{describe(j.schedule)}</p>
                <p className="font-mono text-[11px] text-fg-faint">{j.schedule}</p>
                <p className="mt-2 rounded-xl bg-fg/5 px-3 py-2 font-mono text-[12px] break-all text-fg-muted">{j.command}</p>
                {j.description && <p className="mt-1.5 text-xs text-fg-faint">{j.description}</p>}
              </div>
            </div>
            {!readOnly && (
              <div className="mt-2 flex items-center gap-2 border-t border-line pt-1">
                <div className="flex-1">
                  <Toggle
                    label={j.active ? m.cron.enabled : m.cron.disabled}
                    checked={j.active}
                    onChange={async (v) => {
                      const r = await run(() => api<CronJob>(`${panel}/cron/${j.id}`, { method: "PATCH", body: { active: v } }));
                      if (r.ok) jobs.mutate((d) => d && { items: d.items.map((x) => (x.id === j.id ? { ...x, active: v } : x)) });
                    }}
                  />
                </div>
                <IconButton label={m.common.delete} className="text-bad" onClick={() => setRemove(j)}>
                  <Trash2 className="size-5" />
                </IconButton>
              </div>
            )}
          </Card>
        ))}
      </div>
      {adding && <CreateCron onClose={() => setAdding(false)} onCreated={jobs.reload} />}
      <ConfirmSheet
        open={!!remove}
        danger
        onClose={() => setRemove(null)}
        title={m.common.delete}
        message={m.cron.deleteConfirm}
        confirmLabel={m.common.delete}
        onConfirm={async () => {
          const r = await run(() => api(`${panel}/cron/${remove!.id}`, { method: "DELETE" }));
          if (r.ok) await jobs.reload();
        }}
      />
    </div>
  );
}

function CreateCron({ onClose, onCreated }: { onClose: () => void; onCreated: () => Promise<void> }) {
  const { m } = useI18n();
  const { panel } = useAccount();
  const run = useAction();
  const [command, setCommand] = useState("");
  const [schedule, setSchedule] = useState<string>(cronPresets[2].schedule);
  const [custom, setCustom] = useState(false);
  const [description, setDescription] = useState("");
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  return (
    <Sheet open onClose={onClose} title={m.cron.add}>
      <form
        className="space-y-4"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const r = await run(() => api(`${panel}/cron`, { method: "POST", body: { command, schedule, description } }), m.cron.created);
          setBusy(false);
          if (r.ok) {
            onClose();
            await onCreated();
          } else setErrors(fieldErrors(r.error));
        }}
      >
        <Field label={m.cron.command} hint={m.cron.commandHint} error={errors.command}>
          {(id, d) => (
            <textarea
              id={id}
              aria-describedby={d}
              value={command}
              onChange={(e) => setCommand(e.target.value.replace(/[\r\n]/g, " "))}
              rows={2}
              spellCheck={false}
              autoCapitalize="none"
              className="w-full rounded-2xl border border-line-strong bg-surface px-4 py-3 font-mono text-[14px] outline-none focus:border-primary-500 focus:ring-4 focus:ring-primary-500/15"
            />
          )}
        </Field>
        <div>
          <p className="mb-2 text-[13px] font-semibold text-fg-muted">{m.cron.schedule}</p>
          <div className="flex flex-wrap gap-2">
            {cronPresets.map((p) => (
              <button
                key={p.key}
                type="button"
                aria-pressed={!custom && schedule === p.schedule}
                onClick={() => (setCustom(false), setSchedule(p.schedule))}
                className="tap rounded-full border border-line-strong px-3.5 py-2 text-[13px] font-semibold aria-pressed:border-transparent aria-pressed:bg-amber-500 aria-pressed:text-black"
              >
                {m.cron.presets[p.key]}
              </button>
            ))}
            <button type="button" aria-pressed={custom} onClick={() => setCustom(true)} className="tap rounded-full border border-line-strong px-3.5 py-2 text-[13px] font-semibold aria-pressed:border-transparent aria-pressed:bg-amber-500 aria-pressed:text-black">
              {m.cron.custom}
            </button>
          </div>
          {custom && (
            <div className="mt-3">
              <Field label="crontab" hint={m.cron.fields} error={errors.schedule || (schedule && !validSchedule(schedule) ? m.errors.validation_error : undefined)}>
                {(id, d) => <Input id={id} aria-describedby={d} value={schedule} onChange={(e) => setSchedule(e.target.value)} className="font-mono" placeholder="*/10 * * * *" />}
              </Field>
            </div>
          )}
        </div>
        <Field label={m.cron.description}>{(id) => <Input id={id} value={description} onChange={(e) => setDescription(e.target.value)} maxLength={200} />}</Field>
        <Button type="submit" size="lg" className="w-full" loading={busy} disabled={!command.trim() || !validSchedule(schedule)}>
          {m.common.create}
        </Button>
      </form>
    </Sheet>
  );
}
