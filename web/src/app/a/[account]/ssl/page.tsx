"use client";

import { AlertTriangle, CheckCircle2, Clock, Globe, Lock, LockOpen, Plus, RefreshCw, ShieldCheck, Trash2, Upload } from "lucide-react";
import { useEffect, useState } from "react";
import { useAccount } from "@/components/shell/AccountContext";
import { PageHeader, ReadOnlyBanner } from "@/components/shell/PageHeader";
import { Badge, Button, Card, ConfirmSheet, EmptyState, ErrorState, Field, IconButton, IconTile, Input, ListSkeleton, Sheet, Toggle, useToast } from "@/components/ui";
import { ApiError, api } from "@/lib/api";
import { errorText, fieldErrors, useAction, useResource } from "@/lib/hooks";
import { fmt, useI18n } from "@/lib/i18n";
import type { Messages } from "@/messages/en";

type State = "valid" | "expiring" | "expired" | "pending" | "failed" | "selfsigned" | "none";
type Certificate = {
  name: string;
  kind: "letsencrypt" | "custom" | "selfsigned";
  state: Exclude<State, "selfsigned" | "none">;
  names: string[];
  valid_until?: string;
  sites: string[];
  retrying?: boolean;
};
type SiteSSL = { name: string; names: string[]; secure: boolean; certificate: string; state: State; redirect_http: boolean; hsts: boolean };
type Overview = { certificates: Certificate[]; sites: SiteSSL[] };

const tone = (s: State) => (s === "valid" ? "ok" : s === "expired" || s === "failed" || s === "none" ? "bad" : "warn");
const trusted = (s: State) => s === "valid" || s === "expiring";

/** Does certificate c cover every one of names (wildcards one level deep)? */
function covers(c: Certificate, names: string[]) {
  return names.every((n) => c.names.includes(n) || c.names.includes("*" + n.slice(n.indexOf("."))));
}

const textareaClass =
  "w-full rounded-2xl border border-line-strong bg-surface px-4 py-3 font-mono text-[12px] leading-snug outline-none focus:border-primary-500 focus:ring-4 focus:ring-primary-500/15 aria-[invalid=true]:border-bad";

export default function SSLPage() {
  const { m } = useI18n();
  const { panel, readOnly } = useAccount();
  const data = useResource<Overview>(`${panel}/ssl`);
  const run = useAction();
  const [order, setOrder] = useState<SiteSSL | null>(null);
  const [choose, setChoose] = useState<SiteSSL | null>(null);
  const [install, setInstall] = useState<Certificate | null>(null);
  const [upload, setUpload] = useState(false);
  const [remove, setRemove] = useState<Certificate | null>(null);

  const pending = data.data?.certificates.some((c) => c.state === "pending");
  const { reload } = data;
  // an order finishes within minutes: follow it without a pull to refresh
  useEffect(() => {
    if (!pending) return;
    const t = setInterval(reload, 10_000);
    return () => clearInterval(t);
  }, [pending, reload]);

  const sites = data.data?.sites ?? [];
  const certs = data.data?.certificates ?? [];
  const ok = sites.filter((s) => trusted(s.state)).length;

  async function patchSite(site: SiteSSL, body: Record<string, boolean>) {
    const r = await run(() => api(`${panel}/sites/${encodeURIComponent(site.name)}`, { method: "PATCH", body }));
    if (r.ok) reload();
  }

  return (
    <div>
      <PageHeader
        title={m.ssl.title}
        subtitle={m.help.ssl}
        back
        actions={
          <IconButton label={m.common.refresh} onClick={reload}>
            <RefreshCw className="size-5" />
          </IconButton>
        }
      />
      {readOnly && <ReadOnlyBanner />}
      <div className="space-y-6 px-4">
        {data.loading && !data.data && <ListSkeleton rows={3} />}
        {data.error ? <ErrorState message={errorText(data.error, m)} onRetry={reload} /> : null}

        {data.data && (
          <>
            <Card className="flex items-center gap-3 p-4">
              <IconTile tint={ok === sites.length ? "emerald" : "amber"}>
                <ShieldCheck className="size-5" />
              </IconTile>
              <div className="min-w-0 flex-1">
                <p className="font-semibold">{fmt(m.ssl.summary, { ok, total: sites.length })}</p>
                <p className="text-xs text-fg-faint">{m.ssl.autoRenew}</p>
              </div>
            </Card>

            <section aria-labelledby="ssl-sites">
              <h2 id="ssl-sites" className="mb-2 px-1 text-[13px] font-semibold uppercase tracking-wide text-fg-faint">
                {m.ssl.sites}
              </h2>
              <ul className="space-y-3">
                {sites.map((s, i) => (
                  <li key={s.name} className="animate-rise" style={{ animationDelay: `${i * 40}ms` }}>
                    <SiteCard
                      site={s}
                      cert={certs.find((c) => c.name === s.certificate)}
                      pendingFor={certs.find((c) => c.state === "pending" && (c.names.includes(s.name) || c.sites.includes(s.name)))}
                      readOnly={readOnly}
                      onOrder={() => setOrder(s)}
                      onChoose={() => setChoose(s)}
                      onPatch={(b) => patchSite(s, b)}
                    />
                  </li>
                ))}
              </ul>
            </section>

            <section aria-labelledby="ssl-certs">
              <div className="mb-2 flex items-center justify-between px-1">
                <h2 id="ssl-certs" className="text-[13px] font-semibold uppercase tracking-wide text-fg-faint">
                  {m.ssl.certificates}
                </h2>
                {!readOnly && (
                  <Button size="sm" variant="secondary" icon={<Upload className="size-4" />} onClick={() => setUpload(true)}>
                    {m.ssl.upload}
                  </Button>
                )}
              </div>
              {certs.length === 0 && <EmptyState icon={<Lock className="size-7" />} title={m.ssl.noCertificates} />}
              <ul className="space-y-3">
                {certs.map((c, i) => (
                  <li key={c.name} className="animate-rise" style={{ animationDelay: `${i * 40}ms` }}>
                    <CertCard cert={c} readOnly={readOnly} onInstall={() => setInstall(c)} onDelete={() => setRemove(c)} />
                  </li>
                ))}
              </ul>
            </section>
          </>
        )}
      </div>

      {order && <OrderSheet site={order} onClose={() => setOrder(null)} onDone={reload} />}
      {choose && (
        <ChooseSheet
          title={choose.name}
          options={certs.filter((c) => c.name !== choose.certificate && (c.state === "valid" || c.state === "expiring") && (c.kind === "selfsigned" || covers(c, [choose.name])))}
          onClose={() => setChoose(null)}
          onPick={async (c) => {
            const r = await run(() => api(`${panel}/ssl/certificates/${encodeURIComponent(c.name)}/assign`, { method: "POST", body: { site: choose.name, redirect_http: c.kind !== "selfsigned" } }), m.ssl.assigned);
            if (r.ok) {
              setChoose(null);
              reload();
            }
          }}
        />
      )}
      {install && (
        <ChooseSiteSheet
          cert={install}
          sites={sites.filter((s) => s.certificate !== install.name && (install.kind === "selfsigned" || covers(install, [s.name])))}
          onClose={() => setInstall(null)}
          onPick={async (s) => {
            const r = await run(() => api(`${panel}/ssl/certificates/${encodeURIComponent(install.name)}/assign`, { method: "POST", body: { site: s.name, redirect_http: install.kind !== "selfsigned" } }), m.ssl.assigned);
            if (r.ok) {
              setInstall(null);
              reload();
            }
          }}
        />
      )}
      {upload && <UploadSheet sites={sites} onClose={() => setUpload(false)} onDone={reload} />}
      <ConfirmSheet
        open={!!remove}
        onClose={() => setRemove(null)}
        title={m.common.delete}
        message={remove ? fmt(m.ssl.deleteConfirm, { name: remove.name }) : ""}
        confirmLabel={m.common.delete}
        danger
        onConfirm={async () => {
          const r = await run(() => api(`${panel}/ssl/certificates/${encodeURIComponent(remove!.name)}`, { method: "DELETE" }), m.ssl.deleted);
          if (r.ok) {
            setRemove(null);
            reload();
          }
        }}
      />
    </div>
  );
}

function StateBadge({ state, m }: { state: State; m: Messages }) {
  const Icon = state === "valid" ? CheckCircle2 : state === "pending" ? Clock : state === "none" ? LockOpen : AlertTriangle;
  return (
    <Badge tone={tone(state)}>
      <Icon className="size-3" aria-hidden /> {m.ssl.state[state]}
    </Badge>
  );
}

function SiteCard({
  site,
  cert,
  pendingFor,
  readOnly,
  onOrder,
  onChoose,
  onPatch,
}: {
  site: SiteSSL;
  cert?: Certificate;
  pendingFor?: Certificate;
  readOnly: boolean;
  onOrder: () => void;
  onChoose: () => void;
  onPatch: (body: Record<string, boolean>) => void;
}) {
  const { m } = useI18n();
  const state: State = pendingFor && !trusted(site.state) ? "pending" : site.state;
  const good = trusted(site.state);
  return (
    <Card className="p-4">
      <div className="flex items-center gap-3">
        <IconTile tint={good ? "emerald" : state === "pending" ? "blue" : "amber"}>{good ? <Lock className="size-5" /> : <Globe className="size-5" />}</IconTile>
        <div className="min-w-0 flex-1">
          <p className="truncate font-semibold">{site.name}</p>
          <div className="mt-1 flex flex-wrap items-center gap-1.5">
            <StateBadge state={state} m={m} />
            {cert?.valid_until && good && <span className="text-xs text-fg-faint">{fmt(m.ssl.until, { date: cert.valid_until })}</span>}
          </div>
        </div>
      </div>
      {state === "pending" && (
        <p className="mt-3 text-xs text-fg-faint">
          {pendingFor?.retrying ? m.ssl.retrying + ". " : ""}
          {m.ssl.pendingHint}
        </p>
      )}
      {site.secure && (
        <div className="mt-3 space-y-1 border-t border-line pt-2">
          <Toggle label={m.sites.httpsRedirect} checked={site.redirect_http} disabled={readOnly || !good} onChange={(v) => onPatch({ redirect_http: v })} />
          <Toggle label={m.sites.hsts} hint={m.sites.hstsHint} checked={site.hsts} disabled={readOnly || !good} onChange={(v) => onPatch({ hsts: v })} />
        </div>
      )}
      {!readOnly && (
        <div className="mt-3 grid gap-2">
          <Button size="md" variant={good ? "secondary" : "primary"} icon={<ShieldCheck className="size-4" />} disabled={state === "pending"} onClick={onOrder}>
            {good ? m.ssl.renew : m.ssl.getFree}
          </Button>
          <Button size="md" variant="secondary" icon={<Lock className="size-4" />} onClick={onChoose}>
            {m.ssl.change}
          </Button>
        </div>
      )}
    </Card>
  );
}

function CertCard({ cert, readOnly, onInstall, onDelete }: { cert: Certificate; readOnly: boolean; onInstall: () => void; onDelete: () => void }) {
  const { m } = useI18n();
  const usable = cert.state === "valid" || cert.state === "expiring";
  return (
    <Card className="p-4">
      <div className="flex items-start gap-3">
        <IconTile tint={cert.kind === "letsencrypt" ? "emerald" : cert.kind === "custom" ? "violet" : "amber"}>
          <Lock className="size-5" />
        </IconTile>
        <div className="min-w-0 flex-1">
          <p className="truncate font-mono text-[14px] font-semibold">{cert.name}</p>
          <div className="mt-1 flex flex-wrap gap-1.5">
            <Badge>{m.ssl.kind[cert.kind]}</Badge>
            <StateBadge state={cert.kind === "selfsigned" ? "selfsigned" : cert.state} m={m} />
          </div>
          <p className="mt-2 break-words text-xs text-fg-subtle">{cert.names.join(", ")}</p>
          <p className="mt-0.5 text-xs text-fg-faint">
            {cert.valid_until && cert.state !== "pending" && cert.state !== "failed" ? fmt(m.ssl.until, { date: cert.valid_until }) + " · " : ""}
            {cert.sites.length ? fmt(m.ssl.usedBy, { sites: cert.sites.join(", ") }) : m.ssl.unused}
          </p>
        </div>
      </div>
      {!readOnly && (usable || cert.sites.length === 0) && (
        <div className="mt-3 grid grid-cols-2 gap-2">
          <Button size="sm" variant="secondary" icon={<Plus className="size-4" />} disabled={!usable} onClick={onInstall}>
            {m.ssl.install}
          </Button>
          <Button size="sm" variant="secondary" className="text-bad" icon={<Trash2 className="size-4" />} disabled={cert.sites.length > 0} onClick={onDelete}>
            {m.common.delete}
          </Button>
        </div>
      )}
    </Card>
  );
}

function OrderSheet({ site, onClose, onDone }: { site: SiteSSL; onClose: () => void; onDone: () => void }) {
  const { m } = useI18n();
  const { panel } = useAccount();
  const toast = useToast();
  const [names, setNames] = useState<string[]>(site.names);
  const [redirect, setRedirect] = useState(true);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");

  async function submit() {
    setBusy(true);
    setProblem("");
    try {
      const r = await api<{ status: string }>(`${panel}/ssl/letsencrypt`, { method: "POST", body: { site: site.name, names, redirect_http: redirect } });
      toast(r.status === "installed" ? m.ssl.installed : m.ssl.requested);
      onDone();
      onClose();
    } catch (e) {
      if (e instanceof ApiError && e.code === "dns_not_pointing" && e.details) {
        const d = e.details as unknown as { names?: string[]; ip?: string };
        setProblem(fmt(m.ssl.dnsProblem, { names: (d.names ?? []).join(", "), ip: d.ip ?? "" }));
      } else setProblem(errorText(e, m));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Sheet
      open
      onClose={onClose}
      title={m.ssl.leTitle}
      footer={
        <Button size="lg" className="w-full" loading={busy} disabled={names.length === 0} icon={<ShieldCheck className="size-5" />} onClick={submit}>
          {m.ssl.order}
        </Button>
      }
    >
      <div className="space-y-4">
        <div>
          <p className="text-[13px] font-semibold text-fg-muted">{m.ssl.leNames}</p>
          <p className="mb-2 text-xs text-fg-faint">{m.ssl.leNamesHint}</p>
          <div className="space-y-1">
            {site.names.map((n) => (
              <Toggle
                key={n}
                label={n}
                checked={names.includes(n)}
                disabled={n === site.name}
                onChange={(v) => setNames((cur) => (v ? [...cur, n] : cur.filter((x) => x !== n)))}
              />
            ))}
          </div>
        </div>
        <Toggle label={m.ssl.redirect} checked={redirect} onChange={setRedirect} />
        {problem && (
          <p role="alert" className="rounded-2xl bg-tint-rose px-4 py-3 text-sm text-ink-rose">
            {problem}
          </p>
        )}
      </div>
    </Sheet>
  );
}

function ChooseSheet({ title, options, onClose, onPick }: { title: string; options: Certificate[]; onClose: () => void; onPick: (c: Certificate) => void }) {
  const { m } = useI18n();
  return (
    <Sheet open onClose={onClose} title={`${m.ssl.chooseCert}: ${title}`}>
      {options.length === 0 ? (
        <p className="py-4 text-center text-sm text-fg-faint">{m.ssl.noFitting}</p>
      ) : (
        <ul className="space-y-2">
          {options.map((c) => (
            <li key={c.name}>
              <button type="button" onClick={() => onPick(c)} className="tap w-full rounded-2xl border border-line-strong p-3 text-left">
                <p className="font-mono text-[14px] font-semibold">{c.name}</p>
                <p className="text-xs text-fg-faint">
                  {m.ssl.kind[c.kind]} · {c.valid_until ? fmt(m.ssl.until, { date: c.valid_until }) : ""}
                </p>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Sheet>
  );
}

function ChooseSiteSheet({ cert, sites, onClose, onPick }: { cert: Certificate; sites: SiteSSL[]; onClose: () => void; onPick: (s: SiteSSL) => void }) {
  const { m } = useI18n();
  return (
    <Sheet open onClose={onClose} title={`${m.ssl.install}: ${cert.name}`}>
      {sites.length === 0 ? (
        <p className="py-4 text-center text-sm text-fg-faint">{m.ssl.noFitting}</p>
      ) : (
        <ul className="space-y-2">
          {sites.map((s) => (
            <li key={s.name}>
              <button type="button" onClick={() => onPick(s)} className="tap flex w-full items-center gap-3 rounded-2xl border border-line-strong p-3 text-left">
                <Globe className="size-5 text-fg-faint" aria-hidden />
                <span className="font-semibold">{s.name}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Sheet>
  );
}

function UploadSheet({ sites, onClose, onDone }: { sites: SiteSSL[]; onClose: () => void; onDone: () => void }) {
  const { m } = useI18n();
  const { panel } = useAccount();
  const run = useAction();
  const [name, setName] = useState("");
  const [site, setSite] = useState("");
  const [crt, setCrt] = useState("");
  const [key, setKey] = useState("");
  const [chain, setChain] = useState("");
  const [redirect, setRedirect] = useState(true);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const problem = (f: string) => {
    const code = errors[f];
    return code ? ((m.ssl.problems as Record<string, string>)[code] ?? code) : undefined;
  };

  async function submit() {
    setBusy(true);
    const r = await run(
      () => api(`${panel}/ssl/certificates`, { method: "POST", body: { name: name || undefined, site: site || undefined, certificate: crt, key, chain, redirect_http: redirect } }),
      m.ssl.uploaded
    );
    setBusy(false);
    if (r.ok) {
      // the key leaves the page's memory with the sheet
      setKey("");
      onDone();
      onClose();
    } else setErrors(fieldErrors(r.error));
  }

  const area = (id: string, d: string | undefined, value: string, set: (v: string) => void, field: string, rows: number) => (
    <textarea
      id={id}
      aria-describedby={d}
      aria-invalid={!!errors[field]}
      value={value}
      onChange={(e) => set(e.target.value)}
      rows={rows}
      spellCheck={false}
      autoCapitalize="none"
      autoComplete="off"
      className={textareaClass}
      placeholder="-----BEGIN ...-----"
    />
  );

  return (
    <Sheet
      open
      onClose={onClose}
      title={m.ssl.uploadTitle}
      footer={
        <Button size="lg" className="w-full" loading={busy} disabled={!crt.trim() || !key.trim()} icon={<Upload className="size-5" />} onClick={submit}>
          {m.ssl.upload}
        </Button>
      }
    >
      <div className="space-y-4">
        <p className="text-xs text-fg-faint">{m.ssl.uploadHint}</p>
        <Field label={m.ssl.cert} error={problem("certificate")}>
          {(id, d) => area(id, d, crt, setCrt, "certificate", 5)}
        </Field>
        <Field label={m.ssl.key} error={problem("key")}>
          {(id, d) => area(id, d, key, setKey, "key", 5)}
        </Field>
        <Field label={m.ssl.chain} error={problem("chain")}>
          {(id, d) => area(id, d, chain, setChain, "chain", 3)}
        </Field>
        <Field label={m.ssl.name} error={problem("name")}>
          {(id, d) => <Input id={id} aria-describedby={d} value={name} onChange={(e) => setName(e.target.value)} placeholder="example.uz_2027" />}
        </Field>
        <Field label={m.ssl.site} error={problem("site")}>
          {(id, d) => (
            <select id={id} aria-describedby={d} value={site} onChange={(e) => setSite(e.target.value)} className="h-12 w-full rounded-2xl border border-line-strong bg-surface px-4 text-[15px] outline-none focus:border-primary-500">
              <option value="">{m.ssl.noSite}</option>
              {sites.map((s) => (
                <option key={s.name} value={s.name}>
                  {s.name}
                </option>
              ))}
            </select>
          )}
        </Field>
        {site && <Toggle label={m.sites.httpsRedirect} checked={redirect} onChange={setRedirect} />}
      </div>
    </Sheet>
  );
}
