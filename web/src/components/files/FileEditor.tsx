"use client";

import { Save, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useAccount } from "@/components/shell/AccountContext";
import { Button, ErrorState, IconButton, Skeleton, useToast } from "@/components/ui";
import { api } from "@/lib/api";
import { baseName } from "@/lib/format";
import { errorText, useAction } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";

/**
 * Full-screen text editor. A plain textarea on purpose: it is fast on old
 * phones, works with every on-screen keyboard and never loses typed text.
 */
export function FileEditor({ path, create, onClose, onSaved }: { path: string; create?: boolean; onClose: () => void; onSaved: () => void }) {
  const { m } = useI18n();
  const { panel } = useAccount();
  const run = useAction();
  const toast = useToast();
  const [original, setOriginal] = useState<string | null>(create ? "" : null);
  const [text, setText] = useState("");
  const [error, setError] = useState<unknown>();
  const [saving, setSaving] = useState(false);
  const [created, setCreated] = useState(!create);
  const area = useRef<HTMLTextAreaElement>(null);
  const dirty = original !== null && text !== original;

  useEffect(() => {
    if (create) return;
    api<{ content: string }>(`${panel}/files/content`, { query: { path } })
      .then((r) => {
        setOriginal(r.content);
        setText(r.content);
      })
      .catch(setError);
  }, [panel, path, create]);

  useEffect(() => {
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    const warn = (e: BeforeUnloadEvent) => dirty && e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => {
      document.body.style.overflow = overflow;
      window.removeEventListener("beforeunload", warn);
    };
  }, [dirty]);

  const save = async () => {
    setSaving(true);
    const r = await run(() => api(`${panel}/files/content`, { method: "PUT", body: { path, content: text, create: !created } }));
    setSaving(false);
    if (r.ok) {
      setOriginal(text);
      setCreated(true);
      toast(m.files.saved);
      onSaved();
    }
  };

  const tryClose = () => {
    if (!dirty || window.confirm(m.files.discard)) onClose();
  };

  return createPortal(
    <div role="dialog" aria-modal="true" aria-label={baseName(path)} className="animate-sheet fixed inset-0 z-50 flex flex-col bg-background">
      <header className="pt-safe border-b border-line bg-surface">
        <div className="flex min-h-14 items-center gap-1 px-2">
          <IconButton label={m.common.close} onClick={tryClose}>
            <X className="size-5" />
          </IconButton>
          <div className="min-w-0 flex-1">
            <p className="truncate text-[15px] font-bold">{baseName(path)}</p>
            <p className="truncate text-[11px] text-fg-faint">{dirty ? m.files.unsaved : path}</p>
          </div>
          <Button size="sm" onClick={save} loading={saving} disabled={!dirty && created} icon={<Save className="size-4" />}>
            {m.common.save}
          </Button>
        </div>
      </header>
      {error ? (
        <ErrorState message={errorText(error, m)} />
      ) : original === null ? (
        <div className="space-y-2 p-4">
          {Array.from({ length: 10 }, (_, i) => (
            <Skeleton key={i} className="h-3.5" />
          ))}
        </div>
      ) : (
        <textarea
          ref={area}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === "s") {
              e.preventDefault();
              void save();
            }
            if (e.key === "Tab") {
              e.preventDefault();
              const t = e.currentTarget;
              const { selectionStart: s, selectionEnd: end } = t;
              setText(text.slice(0, s) + "  " + text.slice(end));
              requestAnimationFrame(() => t.setSelectionRange(s + 2, s + 2));
            }
          }}
          spellCheck={false}
          autoCapitalize="none"
          autoCorrect="off"
          wrap="off"
          aria-label={baseName(path)}
          className="pb-safe flex-1 resize-none bg-background p-4 font-mono text-[13px] leading-relaxed text-fg outline-none"
        />
      )}
    </div>,
    document.body
  );
}
