"use client";

import clsx from "clsx";
import {
  Archive,
  CheckSquare,
  ChevronRight,
  Copy,
  Download,
  File,
  FileArchive,
  FileCode,
  FilePlus,
  Folder,
  FolderInput,
  FolderPlus,
  House,
  Link2,
  Lock,
  MoreVertical,
  PackageOpen,
  Pencil,
  Plus,
  Search,
  SquarePen,
  Trash2,
  Upload,
  X,
} from "lucide-react";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useMemo, useRef, useState } from "react";
import { FileEditor } from "@/components/files/FileEditor";
import { PermissionsSheet } from "@/components/files/PermissionsSheet";
import { useAccount } from "@/components/shell/AccountContext";
import { ReadOnlyBanner } from "@/components/shell/PageHeader";
import { Button, ConfirmSheet, EmptyState, ErrorState, Field, IconButton, Input, ListSkeleton, Sheet, useToast } from "@/components/ui";
import { ApiError, api, upload } from "@/lib/api";
import { baseName, bytes, isArchive, isEditable, joinPath, parentPath, relativeTime, validName } from "@/lib/format";
import { errorText, useAction, useResource } from "@/lib/hooks";
import { fmt, useI18n } from "@/lib/i18n";
import type { Entry, Listing } from "@/lib/types";

const UPLOAD_INPUT = "file-upload-input";

type Dialog =
  | { kind: "actions"; entry: Entry }
  | { kind: "create" }
  | { kind: "mkdir" | "mkfile" }
  | { kind: "rename"; entry: Entry }
  | { kind: "transfer"; mode: "move" | "copy"; paths: string[] }
  | { kind: "delete"; paths: string[] }
  | { kind: "zip"; paths: string[] }
  | { kind: "chmod"; entry: Entry }
  | { kind: "edit"; path: string; create?: boolean }
  | null;

interface UploadState {
  name: string;
  progress: number;
  index: number;
  total: number;
}

function iconFor(e: Entry) {
  if (e.type === "dir") return <Folder className="size-5" />;
  if (e.type === "link") return <Link2 className="size-5" />;
  if (isArchive(e.name)) return <FileArchive className="size-5" />;
  if (isEditable(e.name)) return <FileCode className="size-5" />;
  return <File className="size-5" />;
}

function tintFor(e: Entry) {
  if (e.type === "dir") return "bg-tint-blue text-ink-blue";
  if (e.type === "link") return "bg-tint-cyan text-ink-cyan";
  if (isArchive(e.name)) return "bg-tint-amber text-ink-amber";
  if (isEditable(e.name)) return "bg-tint-violet text-ink-violet";
  return "bg-fg/5 text-fg-subtle";
}

/**
 * Where the Files tab opens without ?path=: the sites folder. On a phone most
 * people come to change their site, and its files live in www/<domain>, not in
 * the home folder. The breadcrumb's home button still opens the home itself.
 */
const START_FOLDER = "/www";

function folderOf(params: URLSearchParams): string {
  return params.get("path") || START_FOLDER;
}

function FileManager() {
  const { m, locale } = useI18n();
  const { panel, readOnly } = useAccount();
  const router = useRouter();
  const params = useSearchParams();
  const path = folderOf(params);
  const toast = useToast();
  const run = useAction();

  const listing = useResource<Listing>(`${panel}/files`, { query: { path } });
  // the "Upload files" quick action on the home screen arrives with ?upload=1
  const [dialog, setDialog] = useState<Dialog>(() => (params.get("upload") === "1" && !readOnly ? { kind: "create" } : null));
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [filter, setFilter] = useState("");
  const [searching, setSearching] = useState(false);
  const [uploading, setUploading] = useState<UploadState | null>(null);
  const abort = useRef<AbortController | null>(null);

  const selecting = selected.size > 0;
  const close = () => setDialog(null);

  useEffect(() => {
    if (params.get("upload") === "1") router.replace(`?path=${encodeURIComponent(path)}`);
  }, [params, path, router]);

  // a hosting without www/ (unusual): start from the home folder instead
  const missingStart = !params.get("path") && listing.error instanceof ApiError && listing.error.code === "not_found";
  useEffect(() => {
    if (missingStart) router.replace("?path=%2F");
  }, [missingStart, router]);

  const entries = useMemo(() => {
    const list = [...(listing.data?.entries ?? [])].sort((a, b) =>
      (a.type === "dir") === (b.type === "dir") ? a.name.localeCompare(b.name) : a.type === "dir" ? -1 : 1
    );
    const q = filter.trim().toLowerCase();
    return q ? list.filter((e) => e.name.toLowerCase().includes(q)) : list;
  }, [listing.data, filter]);

  const go = (p: string) => router.push(`?path=${encodeURIComponent(p)}`);
  const crumbs = path.split("/").filter(Boolean);

  const open = (e: Entry) => {
    if (selecting) return toggle(e);
    if (e.type === "dir") return go(joinPath(path, e.name));
    if (e.type === "file" && isEditable(e.name) && !readOnly) return setDialog({ kind: "edit", path: joinPath(path, e.name) });
    setDialog({ kind: "actions", entry: e });
  };

  const toggle = (e: Entry) =>
    setSelected((s) => {
      const n = new Set(s);
      const p = joinPath(path, e.name);
      if (n.has(p)) n.delete(p);
      else n.add(p);
      return n;
    });

  const done = async (message?: string) => {
    setSelected(new Set());
    close();
    if (message) toast(message);
    await listing.reload();
  };

  /* --------------------------------------------------------------- upload --- */

  const uploadFiles = async (list: File[]) => {
    if (!list.length) return;
    abort.current = new AbortController();
    for (let i = 0; i < list.length; i++) {
      const f = list[i];
      const target = joinPath(path, f.name);
      setUploading({ name: f.name, progress: 0, index: i + 1, total: list.length });
      const send = (overwrite: boolean) =>
        upload(`${panel}/files/upload`, { path: target, overwrite: overwrite ? 1 : undefined }, f, (p) =>
          setUploading((u) => u && { ...u, progress: p }), abort.current!.signal);
      try {
        try {
          await send(false);
        } catch (e) {
          if (e instanceof ApiError && e.code === "exists" && window.confirm(fmt(m.files.fileExists, { name: f.name }))) await send(true);
          else throw e;
        }
      } catch (e) {
        if (e instanceof DOMException && e.name === "AbortError") break;
        if (!(e instanceof ApiError && e.code === "exists")) toast(`${f.name}: ${errorText(e, m)}`, "bad");
      }
    }
    setUploading(null);
    toast(m.files.uploaded);
    await listing.reload();
  };

  /* ------------------------------------------------------------- download --- */

  const download = async (e: Entry) => {
    close();
    await run(async () => {
      const resp = await api<Response>(`${panel}/files/download`, { query: { path: joinPath(path, e.name) }, responseType: "response" });
      const blob = await resp.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = e.name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 10_000);
    });
  };

  const extract = async (e: Entry) => {
    const archive = joinPath(path, e.name);
    const dest = joinPath(path, e.name.replace(/\.(zip|tar\.gz|tgz|tar)$/i, ""));
    close();
    const r = await run(() => api<{ files: number }>(`${panel}/files/extract`, { method: "POST", body: { archive, dest, overwrite: false } }));
    if (r.ok) await done(fmt(m.files.extracted, { count: r.value.files }));
  };

  /* ---------------------------------------------------------------- render --- */

  return (
    <div>
      <header className="pt-safe sticky top-0 z-20 bg-background/85 backdrop-blur-xl">
        {selecting ? (
          <div className="flex min-h-15 items-center gap-1 px-3">
            <IconButton label={m.common.cancel} onClick={() => setSelected(new Set())}>
              <X className="size-5" />
            </IconButton>
            <p className="flex-1 text-lg font-bold">{fmt(m.files.selected, { count: selected.size })}</p>
            <IconButton label={m.files.selectAll} onClick={() => setSelected(new Set(entries.map((e) => joinPath(path, e.name))))}>
              <CheckSquare className="size-5" />
            </IconButton>
          </div>
        ) : searching ? (
          <div className="flex min-h-15 items-center gap-2 px-3">
            <Input autoFocus value={filter} onChange={(e) => setFilter(e.target.value)} placeholder={m.common.search} className="h-11" aria-label={m.common.search} />
            <IconButton label={m.common.close} onClick={() => (setSearching(false), setFilter(""))}>
              <X className="size-5" />
            </IconButton>
          </div>
        ) : (
          <div className="flex min-h-15 items-center gap-1 px-3">
            <h1 className="flex-1 pl-2 text-xl font-extrabold tracking-tight">{m.files.title}</h1>
            <IconButton label={m.common.search} onClick={() => setSearching(true)}>
              <Search className="size-5" />
            </IconButton>
          </div>
        )}
        {/* breadcrumbs */}
        <nav aria-label="Path" className="no-scrollbar flex items-center gap-1 overflow-x-auto px-4 pb-2.5">
          <button onClick={() => go("/")} className={clsx("tap flex shrink-0 items-center gap-1.5 rounded-full px-3 py-1.5 text-[13px] font-semibold", crumbs.length ? "bg-fg/5 text-fg-muted" : "bg-primary-600 text-white")}>
            <House className="size-3.5" aria-hidden /> {m.files.home}
          </button>
          {crumbs.map((c, i) => {
            const last = i === crumbs.length - 1;
            return (
              <span key={i} className="flex shrink-0 items-center gap-1">
                <ChevronRight className="size-3.5 text-fg-ghost" aria-hidden />
                <button
                  onClick={() => go(`/${crumbs.slice(0, i + 1).join("/")}`)}
                  aria-current={last ? "location" : undefined}
                  className={clsx("tap max-w-44 truncate rounded-full px-3 py-1.5 text-[13px] font-semibold", last ? "bg-primary-600 text-white" : "bg-fg/5 text-fg-muted")}
                >
                  {c}
                </button>
              </span>
            );
          })}
        </nav>
      </header>

      {readOnly && <ReadOnlyBanner />}

      {uploading && (
        <div role="status" className="animate-rise mx-4 mb-3 rounded-2xl border border-line bg-card p-3.5 shadow-card">
          <div className="flex items-center gap-3">
            <Upload className="size-4 shrink-0 text-ink-blue" aria-hidden />
            <p className="min-w-0 flex-1 truncate text-[13px] font-semibold">
              {fmt(m.files.uploading, { name: uploading.name })} {uploading.total > 1 && <span className="text-fg-faint">({uploading.index}/{uploading.total})</span>}
            </p>
            <span className="text-xs font-bold tabular-nums">{Math.round(uploading.progress * 100)}%</span>
            <IconButton label={m.common.cancel} className="size-8" onClick={() => abort.current?.abort()}>
              <X className="size-4" />
            </IconButton>
          </div>
          <div className="mt-2.5 h-1.5 overflow-hidden rounded-full bg-fg/8">
            <div className="h-full origin-left rounded-full bg-gradient-to-r from-primary-500 to-cyan-400 transition-transform" style={{ transform: `scaleX(${uploading.progress})` }} />
          </div>
        </div>
      )}

      <div className="px-2">
        {listing.loading && !listing.data && <ListSkeleton rows={8} />}
        {listing.error ? <ErrorState message={errorText(listing.error, m)} onRetry={listing.reload} /> : null}
        {listing.data && entries.length === 0 && <EmptyState icon={<Folder className="size-7" />} title={m.files.empty} />}
        {listing.data?.truncated && <p className="px-3 py-2 text-xs text-fg-faint">{m.files.truncated}</p>}

        <ul className={clsx("transition-opacity", listing.loading && listing.data && "opacity-60")}>
          {path !== "/" && !selecting && (
            <li>
              <button onClick={() => go(parentPath(path))} className="tap flex w-full items-center gap-3 rounded-2xl px-2 py-2.5 text-left">
                <span className="grid size-11 place-items-center rounded-2xl bg-fg/5 text-fg-subtle">
                  <FolderInput className="size-5" aria-hidden />
                </span>
                <span className="font-semibold text-fg-subtle">..</span>
              </button>
            </li>
          )}
          {entries.map((e) => {
            const p = joinPath(path, e.name);
            const isSel = selected.has(p);
            return (
              <li key={e.name}>
                <div className={clsx("flex items-center rounded-2xl transition-colors", isSel && "bg-primary-500/10")}>
                  <button
                    onClick={() => open(e)}
                    onContextMenu={(ev) => {
                      ev.preventDefault();
                      if (!readOnly) toggle(e);
                    }}
                    className="tap flex min-w-0 flex-1 items-center gap-3 px-2 py-2.5 text-left"
                  >
                    <span className={clsx("relative grid size-11 shrink-0 place-items-center rounded-2xl", tintFor(e))}>
                      {iconFor(e)}
                      {isSel && <span className="absolute -right-1 -bottom-1 grid size-5 place-items-center rounded-full bg-primary-600 text-[10px] text-white ring-2 ring-background">✓</span>}
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-[15px] font-medium">{e.name}</span>
                      <span className="block truncate text-xs text-fg-faint">
                        {e.type === "link" && e.target ? fmt(m.files.target, { target: e.target }) : e.type === "dir" ? relativeTime(e.modified, locale) : `${bytes(e.size)} · ${relativeTime(e.modified, locale)}`}
                      </span>
                    </span>
                  </button>
                  {!selecting && (
                    <IconButton label={`${m.common.more}: ${e.name}`} onClick={() => setDialog({ kind: "actions", entry: e })}>
                      <MoreVertical className="size-5" />
                    </IconButton>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      </div>

      {/* bottom action bar while selecting */}
      {selecting && (
        <div className="animate-rise fixed inset-x-0 bottom-[calc(env(safe-area-inset-bottom)+76px)] z-30 mx-auto flex max-w-lg justify-center px-4">
          <div className="flex gap-1 rounded-3xl border border-line bg-elevated p-1.5 shadow-pop">
            {[
              { label: m.files.move, icon: FolderInput, onClick: () => setDialog({ kind: "transfer", mode: "move", paths: [...selected] }) },
              { label: m.files.copy, icon: Copy, onClick: () => setDialog({ kind: "transfer", mode: "copy", paths: [...selected] }) },
              { label: m.files.compress, icon: Archive, onClick: () => setDialog({ kind: "zip", paths: [...selected] }) },
              { label: m.files.delete, icon: Trash2, onClick: () => setDialog({ kind: "delete", paths: [...selected] }), danger: true },
            ].map((b) => (
              <button key={b.label} onClick={b.onClick} className={clsx("tap flex w-18 flex-col items-center gap-1 rounded-2xl py-2 text-[10.5px] font-semibold", b.danger ? "text-bad" : "text-fg-muted")}>
                <b.icon className="size-5" aria-hidden />
                <span className="line-clamp-1">{b.label}</span>
              </button>
            ))}
          </div>
        </div>
      )}

      {/* floating create button */}
      {!selecting && !readOnly && (
        <button
          onClick={() => setDialog({ kind: "create" })}
          aria-label={m.common.create}
          className="tap animate-pop fixed right-[max(1.25rem,calc(50%-15rem))] bottom-[calc(env(safe-area-inset-bottom)+88px)] z-30 grid size-15 place-items-center rounded-[22px] bg-gradient-to-br from-primary-500 to-violet-600 text-white shadow-[0_12px_32px_-8px_rgb(79_70_229/0.7)]"
        >
          <Plus className="size-7" strokeWidth={2.5} />
        </button>
      )}

      <input
        id={UPLOAD_INPUT}
        type="file"
        multiple
        hidden
        onChange={(e) => {
          const files = Array.from(e.target.files ?? []);
          e.target.value = ""; // the same file can be picked again
          setDialog(null);
          void uploadFiles(files);
        }}
      />

      {/* ------------------------------------------------------------ dialogs --- */}

      <Sheet open={dialog?.kind === "create"} onClose={close} title={m.common.create}>
        <div className="grid grid-cols-3 gap-3 pb-2">
          <label htmlFor={UPLOAD_INPUT} className="tap flex cursor-pointer flex-col items-center gap-2.5 rounded-3xl border border-line p-4">
            <span className="grid size-12 place-items-center rounded-2xl bg-tint-blue text-ink-blue">
              <Upload className="size-6" aria-hidden />
            </span>
            <span className="text-[13px] font-semibold">{m.files.upload}</span>
          </label>
          {[
            { label: m.files.newFolder, icon: FolderPlus, tint: "bg-tint-emerald text-ink-emerald", kind: "mkdir" as const },
            { label: m.files.newFile, icon: FilePlus, tint: "bg-tint-violet text-ink-violet", kind: "mkfile" as const },
          ].map((b) => (
            <button key={b.label} onClick={() => setDialog({ kind: b.kind })} className="tap flex flex-col items-center gap-2.5 rounded-3xl border border-line p-4">
              <span className={clsx("grid size-12 place-items-center rounded-2xl", b.tint)}>
                <b.icon className="size-6" aria-hidden />
              </span>
              <span className="text-[13px] font-semibold">{b.label}</span>
            </button>
          ))}
        </div>
      </Sheet>

      {dialog?.kind === "actions" && (
        <Sheet open onClose={close} title={dialog.entry.name}>
          <ActionList
            items={[
              dialog.entry.type === "dir" && { label: m.common.open, icon: Folder, onClick: () => (close(), go(joinPath(path, dialog.entry.name))) },
              dialog.entry.type === "file" && isEditable(dialog.entry.name) && !readOnly && { label: m.files.edit, icon: SquarePen, onClick: () => setDialog({ kind: "edit", path: joinPath(path, dialog.entry.name) }) },
              dialog.entry.type === "file" && { label: m.files.download, icon: Download, onClick: () => download(dialog.entry) },
              dialog.entry.type === "file" && isArchive(dialog.entry.name) && !readOnly && { label: m.files.extract, icon: PackageOpen, onClick: () => extract(dialog.entry) },
              !readOnly && { label: m.files.rename, icon: Pencil, onClick: () => setDialog({ kind: "rename", entry: dialog.entry }) },
              !readOnly && { label: m.files.move, icon: FolderInput, onClick: () => setDialog({ kind: "transfer", mode: "move", paths: [joinPath(path, dialog.entry.name)] }) },
              !readOnly && { label: m.files.copy, icon: Copy, onClick: () => setDialog({ kind: "transfer", mode: "copy", paths: [joinPath(path, dialog.entry.name)] }) },
              !readOnly && { label: m.files.compress, icon: Archive, onClick: () => setDialog({ kind: "zip", paths: [joinPath(path, dialog.entry.name)] }) },
              !readOnly && dialog.entry.type !== "link" && { label: m.files.permissions, icon: Lock, onClick: () => setDialog({ kind: "chmod", entry: dialog.entry }) },
              !readOnly && { label: m.files.delete, icon: Trash2, danger: true, onClick: () => setDialog({ kind: "delete", paths: [joinPath(path, dialog.entry.name)] }) },
            ]}
          />
          <p className="mt-3 px-1 font-mono text-[11px] text-fg-faint">
            {dialog.entry.mode} · {dialog.entry.type === "file" ? bytes(dialog.entry.size) : dialog.entry.type}
          </p>
        </Sheet>
      )}

      {(dialog?.kind === "mkdir" || dialog?.kind === "mkfile") && (
        <NameSheet
          title={dialog.kind === "mkdir" ? m.files.newFolder : m.files.newFile}
          initial=""
          onClose={close}
          onSubmit={async (name) => {
            const p = joinPath(path, name);
            if (dialog.kind === "mkfile") return setDialog({ kind: "edit", path: p, create: true });
            const r = await run(() => api(`${panel}/files/mkdir`, { method: "POST", body: { path: p } }));
            if (r.ok) await done();
          }}
        />
      )}

      {dialog?.kind === "rename" && (
        <NameSheet
          title={m.files.rename}
          initial={dialog.entry.name}
          onClose={close}
          onSubmit={async (name) => {
            if (name === dialog.entry.name) return close();
            const r = await run(() => api(`${panel}/files/rename`, { method: "POST", body: { from: joinPath(path, dialog.entry.name), to: joinPath(path, name) } }));
            if (r.ok) await done();
          }}
        />
      )}

      {dialog?.kind === "transfer" && (
        <TransferSheet
          mode={dialog.mode}
          initial={path}
          onClose={close}
          onSubmit={async (dest) => {
            for (const from of dialog.paths) {
              const to = joinPath(dest, baseName(from));
              const r = await run(() => api(`${panel}/files/${dialog.mode === "move" ? "rename" : "copy"}`, { method: "POST", body: { from, to } }));
              if (!r.ok) return;
            }
            await done();
          }}
        />
      )}

      {dialog?.kind === "zip" && (
        <NameSheet
          title={m.files.compress}
          label={m.files.archiveName}
          initial={dialog.paths.length === 1 ? `${baseName(dialog.paths[0])}.zip` : "archive.zip"}
          onClose={close}
          onSubmit={async (name) => {
            const r = await run(() => api(`${panel}/files/zip`, { method: "POST", body: { paths: dialog.paths, dest: joinPath(path, name) } }));
            if (r.ok) await done();
          }}
        />
      )}

      {dialog?.kind === "delete" && (
        <ConfirmSheet
          open
          danger
          onClose={close}
          title={m.files.delete}
          message={fmt(m.files.deleteConfirm, { count: dialog.paths.length })}
          confirmLabel={m.common.delete}
          onConfirm={async () => {
            const r = await run(() => api<{ results: { path: string; error?: string }[] }>(`${panel}/files/delete`, { method: "POST", body: { paths: dialog.paths } }));
            if (r.ok) {
              const failed = r.value.results.filter((x) => x.error);
              if (failed.length) toast(`${baseName(failed[0].path)}: ${(m.errors as unknown as Record<string, string>)[failed[0].error!] ?? m.errors.generic}`, "bad");
              await done(failed.length < dialog.paths.length ? m.files.deleted : undefined);
            }
          }}
        />
      )}

      {dialog?.kind === "chmod" && (
        <PermissionsSheet
          entry={dialog.entry}
          onClose={close}
          onSubmit={async (mode) => {
            const r = await run(() => api(`${panel}/files/chmod`, { method: "POST", body: { path: joinPath(path, dialog.entry.name), mode } }));
            if (r.ok) await done(m.files.saved);
          }}
        />
      )}

      {dialog?.kind === "edit" && <FileEditor path={dialog.path} create={dialog.create} onClose={close} onSaved={() => listing.reload()} />}
    </div>
  );
}

type ActionItem = { label: string; icon: React.ComponentType<{ className?: string }>; onClick: () => void; danger?: boolean };

function ActionList({ items }: { items: (ActionItem | false)[] }) {
  return (
    <ul className="-mx-2">
      {items.filter((x): x is ActionItem => !!x).map((a) => (
        <li key={a.label}>
          <button onClick={a.onClick} className={clsx("tap flex w-full items-center gap-4 rounded-2xl px-3 py-3.5 text-left text-[15px] font-medium hover:bg-fg/5", a.danger && "text-bad")}>
            <a.icon className={clsx("size-5", !a.danger && "text-fg-subtle")} />
            {a.label}
          </button>
        </li>
      ))}
    </ul>
  );
}

function NameSheet({ title, label, initial, onClose, onSubmit }: { title: string; label?: string; initial: string; onClose: () => void; onSubmit: (name: string) => Promise<void> | void }) {
  const { m } = useI18n();
  const [name, setName] = useState(initial);
  const [busy, setBusy] = useState(false);
  const ok = validName(name.trim());
  return (
    <Sheet open onClose={onClose} title={title}>
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          if (!ok) return;
          setBusy(true);
          try {
            await onSubmit(name.trim());
          } finally {
            setBusy(false);
          }
        }}
        className="space-y-5"
      >
        <Field label={label ?? m.common.name} error={name && !ok ? m.errors.invalid_path : undefined}>
          {(id, d) => (
            <Input
              id={id}
              aria-describedby={d}
              value={name}
              onChange={(e) => setName(e.target.value)}
              onFocus={(e) => {
                const dot = e.target.value.lastIndexOf(".");
                e.target.setSelectionRange(0, dot > 0 ? dot : e.target.value.length);
              }}
            />
          )}
        </Field>
        <Button type="submit" size="lg" className="w-full" disabled={!ok} loading={busy}>
          {m.common.save}
        </Button>
      </form>
    </Sheet>
  );
}

function TransferSheet({ mode, initial, onClose, onSubmit }: { mode: "move" | "copy"; initial: string; onClose: () => void; onSubmit: (dest: string) => Promise<void> }) {
  const { m } = useI18n();
  const { panel } = useAccount();
  const [dest, setDest] = useState(initial);
  const [busy, setBusy] = useState(false);
  const dirs = useResource<Listing>(`${panel}/files`, { query: { path: dest } });
  const folders = (dirs.data?.entries ?? []).filter((e) => e.type === "dir").sort((a, b) => a.name.localeCompare(b.name));
  return (
    <Sheet
      open
      onClose={onClose}
      title={mode === "move" ? m.files.moveTo : m.files.copyTo}
      footer={
        <Button
          size="lg"
          className="w-full"
          loading={busy}
          onClick={async () => {
            setBusy(true);
            try {
              await onSubmit(dest);
            } finally {
              setBusy(false);
            }
          }}
        >
          {mode === "move" ? m.files.move : m.files.copy} → {dest}
        </Button>
      }
    >
      <p className="mb-2 font-mono text-[13px] text-fg-faint">{dest}</p>
      <ul className="-mx-2 max-h-[45dvh] overflow-y-auto">
        {dest !== "/" && (
          <li>
            <button onClick={() => setDest(parentPath(dest))} className="tap flex w-full items-center gap-3 rounded-2xl px-3 py-3 text-left font-semibold text-fg-subtle">
              <FolderInput className="size-5" aria-hidden /> ..
            </button>
          </li>
        )}
        {folders.map((f) => (
          <li key={f.name}>
            <button onClick={() => setDest(joinPath(dest, f.name))} className="tap flex w-full items-center gap-3 rounded-2xl px-3 py-3 text-left">
              <Folder className="size-5 text-ink-blue" aria-hidden />
              <span className="truncate">{f.name}</span>
            </button>
          </li>
        ))}
        {dirs.loading && !dirs.data && <ListSkeleton rows={3} />}
      </ul>
    </Sheet>
  );
}

/** A folder change remounts the manager: selection, filter and search start fresh. */
function KeyedByFolder() {
  const path = folderOf(useSearchParams());
  return <FileManager key={path} />;
}

export default function Page() {
  return (
    <Suspense>
      <KeyedByFolder />
    </Suspense>
  );
}
