"use client";

import clsx from "clsx";
import { Check, Copy, Eye, EyeOff, Loader2, RefreshCw, Sparkles, X } from "lucide-react";
import { createContext, useCallback, useContext, useEffect, useId, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { generatePassword, passwordProblem } from "@/lib/format";
import { useI18n } from "@/lib/i18n";

/* ----------------------------------------------------------------- button --- */

type ButtonProps = React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "secondary" | "ghost" | "danger";
  size?: "md" | "lg" | "sm";
  loading?: boolean;
  icon?: React.ReactNode;
};

export function Button({ variant = "primary", size = "md", loading, icon, className, children, disabled, ...rest }: ButtonProps) {
  return (
    <button
      {...rest}
      disabled={disabled || loading}
      className={clsx(
        "tap inline-flex items-center justify-center gap-2 rounded-2xl text-center leading-tight font-semibold text-balance disabled:opacity-50 disabled:active:scale-100",
        size === "lg" && "min-h-13 px-5 py-2 text-[16px]",
        size === "md" && "min-h-12 px-4 py-2 text-[15px]",
        size === "sm" && "min-h-10 px-3 py-1.5 text-[14px]",
        variant === "primary" && "bg-primary-600 text-white shadow-[0_6px_20px_-6px_rgb(37_99_235/0.6)]",
        variant === "secondary" && "border border-line-strong bg-surface text-fg hover:bg-fg/[0.03]",
        variant === "ghost" && "text-fg-muted hover:bg-fg/5",
        variant === "danger" && "bg-red-600 text-white",
        className
      )}
    >
      {loading ? <Loader2 className="size-4 animate-spin" aria-hidden /> : icon}
      {children}
    </button>
  );
}

export function IconButton({ label, className, children, ...rest }: React.ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) {
  return (
    <button
      {...rest}
      aria-label={label}
      title={label}
      className={clsx("tap grid size-10 place-items-center rounded-full text-fg-muted hover:bg-fg/5 disabled:opacity-40", className)}
    >
      {children}
    </button>
  );
}

/* ------------------------------------------------------------------- card --- */

export function Card({ className, children, ...rest }: React.HTMLAttributes<HTMLDivElement>) {
  return (
    <div {...rest} className={clsx("rounded-3xl border border-line bg-card shadow-card", className)}>
      {children}
    </div>
  );
}

export type Tint = "blue" | "violet" | "emerald" | "amber" | "rose" | "cyan";

const tints: Record<Tint, string> = {
  blue: "bg-tint-blue text-ink-blue",
  violet: "bg-tint-violet text-ink-violet",
  emerald: "bg-tint-emerald text-ink-emerald",
  amber: "bg-tint-amber text-ink-amber",
  rose: "bg-tint-rose text-ink-rose",
  cyan: "bg-tint-cyan text-ink-cyan",
};

export function IconTile({ tint, children, className }: { tint: Tint; children: React.ReactNode; className?: string }) {
  return <span className={clsx("grid size-11 shrink-0 place-items-center rounded-2xl", tints[tint], className)}>{children}</span>;
}

export function Badge({ tone = "neutral", children }: { tone?: "ok" | "warn" | "bad" | "neutral"; children: React.ReactNode }) {
  return (
    <span
      className={clsx(
        "inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold",
        tone === "ok" && "bg-tint-emerald text-ink-emerald",
        tone === "warn" && "bg-tint-amber text-ink-amber",
        tone === "bad" && "bg-tint-rose text-ink-rose",
        tone === "neutral" && "bg-fg/5 text-fg-subtle"
      )}
    >
      {children}
    </span>
  );
}

/* --------------------------------------------------------------- skeleton --- */

export function Skeleton({ className }: { className?: string }) {
  return <div className={clsx("skeleton", className)} aria-hidden />;
}

export function ListSkeleton({ rows = 5 }: { rows?: number }) {
  return (
    <div className="space-y-2" aria-busy>
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="flex items-center gap-3 rounded-2xl p-3">
          <Skeleton className="size-11 rounded-2xl" />
          <div className="flex-1 space-y-2">
            <Skeleton className="h-3.5 w-2/3" />
            <Skeleton className="h-3 w-1/3" />
          </div>
        </div>
      ))}
    </div>
  );
}

/* ------------------------------------------------------------ empty/error --- */

export function EmptyState({ icon, title, hint, action }: { icon: React.ReactNode; title: string; hint?: string; action?: React.ReactNode }) {
  return (
    <div className="animate-rise flex flex-col items-center px-6 py-14 text-center">
      <div className="mb-4 grid size-16 place-items-center rounded-3xl bg-tint-blue text-ink-blue">{icon}</div>
      <p className="text-base font-semibold">{title}</p>
      {hint && <p className="mt-1.5 max-w-xs text-sm text-fg-faint">{hint}</p>}
      {action && <div className="mt-5">{action}</div>}
    </div>
  );
}

export function ErrorState({ message, onRetry }: { message: string; onRetry?: () => void }) {
  const { m } = useI18n();
  return (
    <div role="alert" className="animate-rise flex flex-col items-center px-6 py-12 text-center">
      <div className="mb-4 grid size-14 place-items-center rounded-3xl bg-tint-rose text-ink-rose">
        <X className="size-6" aria-hidden />
      </div>
      <p className="max-w-xs text-sm text-fg-muted">{message}</p>
      {onRetry && (
        <Button variant="secondary" className="mt-5" icon={<RefreshCw className="size-4" />} onClick={onRetry}>
          {m.common.retry}
        </Button>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ sheet --- */

/**
 * Bottom sheet: the phone-native dialog. Focus moves into it, Escape and the
 * backdrop close it, and the page behind does not scroll.
 */
export function Sheet({
  open,
  onClose,
  title,
  children,
  footer,
}: {
  open: boolean;
  onClose: () => void;
  title?: string;
  children: React.ReactNode;
  footer?: React.ReactNode;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const titleId = useId();
  const { m } = useI18n();
  // the latest onClose without re-running the open/close effect on every render
  const closeRef = useRef(onClose);
  useEffect(() => {
    closeRef.current = onClose;
  });

  useEffect(() => {
    if (!open) return;
    const prev = document.activeElement as HTMLElement | null;
    const overflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && closeRef.current();
    window.addEventListener("keydown", onKey);
    requestAnimationFrame(() => {
      const first = ref.current?.querySelector<HTMLElement>("input,textarea,select,[data-autofocus]");
      (first ?? ref.current)?.focus();
    });
    return () => {
      document.body.style.overflow = overflow;
      window.removeEventListener("keydown", onKey);
      prev?.focus?.();
    };
  }, [open]);

  if (!open || typeof document === "undefined") return null;
  return createPortal(
    <div className="fixed inset-0 z-50 flex items-end justify-center sm:items-center">
      <div className="animate-fade absolute inset-0 bg-scrim backdrop-blur-[2px]" onClick={onClose} aria-hidden />
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-labelledby={title ? titleId : undefined}
        tabIndex={-1}
        className="animate-sheet pb-safe relative flex max-h-[92dvh] w-full max-w-lg flex-col rounded-t-[28px] border border-line bg-elevated shadow-pop outline-none sm:rounded-[28px]"
      >
        <div className="mx-auto mt-2.5 h-1.5 w-10 rounded-full bg-fg/15" aria-hidden />
        {title && (
          <div className="flex items-center justify-between px-5 pt-3 pb-1">
            <h2 id={titleId} className="text-lg font-bold">
              {title}
            </h2>
            <IconButton label={m.common.close} onClick={onClose} className="-mr-2">
              <X className="size-5" />
            </IconButton>
          </div>
        )}
        <div className="overflow-y-auto px-5 pt-2 pb-4">{children}</div>
        {footer && <div className="border-t border-line px-5 py-3">{footer}</div>}
      </div>
    </div>,
    document.body
  );
}

export function ConfirmSheet({
  open,
  onClose,
  title,
  message,
  confirmLabel,
  danger,
  onConfirm,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  message: string;
  confirmLabel: string;
  danger?: boolean;
  onConfirm: () => Promise<void> | void;
}) {
  const { m } = useI18n();
  const [busy, setBusy] = useState(false);
  return (
    <Sheet open={open} onClose={onClose} title={title}>
      <p className="text-[15px] text-fg-muted">{message}</p>
      <div className="mt-6 grid grid-cols-2 gap-3">
        <Button variant="secondary" size="lg" onClick={onClose}>
          {m.common.cancel}
        </Button>
        <Button
          variant={danger ? "danger" : "primary"}
          size="lg"
          loading={busy}
          data-autofocus
          onClick={async () => {
            setBusy(true);
            try {
              await onConfirm();
              onClose();
            } finally {
              setBusy(false);
            }
          }}
        >
          {confirmLabel}
        </Button>
      </div>
    </Sheet>
  );
}

/* ----------------------------------------------------------------- fields --- */

export function Field({ label, hint, error, children }: { label: string; hint?: string; error?: string; children: (id: string, describedBy?: string) => React.ReactNode }) {
  const id = useId();
  const hintId = `${id}-hint`;
  return (
    <div className="space-y-1.5">
      <label htmlFor={id} className="block text-[13px] font-semibold text-fg-muted">
        {label}
      </label>
      {children(id, hint || error ? hintId : undefined)}
      {(error || hint) && (
        <p id={hintId} className={clsx("text-xs", error ? "font-medium text-bad" : "text-fg-faint")}>
          {error || hint}
        </p>
      )}
    </div>
  );
}

export const inputClass =
  "h-12 w-full rounded-2xl border border-line-strong bg-surface px-4 text-[15px] text-fg placeholder:text-fg-ghost outline-none transition-shadow focus:border-primary-500 focus:ring-4 focus:ring-primary-500/15 aria-[invalid=true]:border-bad";

export function Input(props: React.InputHTMLAttributes<HTMLInputElement>) {
  return <input autoComplete="off" autoCapitalize="none" spellCheck={false} {...props} className={clsx(inputClass, props.className)} />;
}

/** Password with show/hide, a generator and live policy feedback. */
export function PasswordInput({
  value,
  onChange,
  id,
  describedBy,
}: {
  value: string;
  onChange: (v: string) => void;
  id: string;
  describedBy?: string;
}) {
  const { m } = useI18n();
  const [visible, setVisible] = useState(false);
  const problem = value ? passwordProblem(value) : null;
  return (
    <div className="space-y-1.5">
      <div className="relative">
        <input
          id={id}
          type={visible ? "text" : "password"}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          autoComplete="new-password"
          aria-describedby={describedBy}
          aria-invalid={!!problem}
          className={clsx(inputClass, "pr-24 font-mono")}
        />
        <div className="absolute inset-y-0 right-1.5 flex items-center">
          <IconButton type="button" label={visible ? m.common.hide : m.common.show} onClick={() => setVisible((v) => !v)} className="size-9">
            {visible ? <EyeOff className="size-4.5" /> : <Eye className="size-4.5" />}
          </IconButton>
          <IconButton
            type="button"
            label={m.common.generate}
            onClick={() => {
              onChange(generatePassword());
              setVisible(true);
            }}
            className="size-9 text-ink-violet"
          >
            <Sparkles className="size-4.5" />
          </IconButton>
        </div>
      </div>
      {problem && <p className="text-xs font-medium text-bad">{m.errors.password[problem]}</p>}
    </div>
  );
}

export function Toggle({ checked, onChange, label, hint, disabled }: { checked: boolean; onChange: (v: boolean) => void; label: string; hint?: string; disabled?: boolean }) {
  const id = useId();
  return (
    <div className="flex items-center gap-3 py-3">
      <div className="min-w-0 flex-1">
        <label htmlFor={id} className="block text-[15px] font-medium">
          {label}
        </label>
        {hint && <p className="text-xs text-fg-faint">{hint}</p>}
      </div>
      <button
        id={id}
        role="switch"
        type="button"
        aria-checked={checked}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={clsx(
          "relative h-7.5 w-12.5 shrink-0 rounded-full transition-colors disabled:opacity-50",
          checked ? "bg-emerald-500" : "bg-fg/15"
        )}
      >
        <span
          className={clsx(
            "absolute top-0.75 left-0.75 size-6 rounded-full bg-white shadow transition-transform",
            checked && "translate-x-5"
          )}
        />
      </button>
    </div>
  );
}

export function Segmented<T extends string>({ value, options, onChange, label }: { value: T; options: { value: T; label: string }[]; onChange: (v: T) => void; label: string }) {
  return (
    <div role="radiogroup" aria-label={label} className="grid auto-cols-fr grid-flow-col gap-1 rounded-2xl bg-fg/5 p-1">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          role="radio"
          aria-checked={value === o.value}
          onClick={() => onChange(o.value)}
          className={clsx(
            "tap h-9 rounded-xl px-2 text-[13px] font-semibold",
            value === o.value ? "bg-surface text-fg shadow-card" : "text-fg-subtle"
          )}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

/* ------------------------------------------------------------------- copy --- */

export function CopyButton({ value, label }: { value: string; label?: string }) {
  const { m } = useI18n();
  const [done, setDone] = useState(false);
  return (
    <IconButton
      type="button"
      label={label ?? m.common.copy}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value);
          setDone(true);
          setTimeout(() => setDone(false), 1400);
        } catch {
          /* clipboard blocked */
        }
      }}
      className="size-9"
    >
      {done ? <Check className="size-4 text-ok" /> : <Copy className="size-4" />}
    </IconButton>
  );
}

export function KeyValue({ label, value, mono, copy }: { label: string; value: string; mono?: boolean; copy?: boolean }) {
  return (
    <div className="flex items-center gap-2 py-2.5">
      <div className="min-w-0 flex-1">
        <p className="text-xs text-fg-faint">{label}</p>
        <p className={clsx("truncate text-[15px]", mono && "font-mono text-[14px]")}>{value}</p>
      </div>
      {copy && <CopyButton value={value} />}
    </div>
  );
}

/* ------------------------------------------------------------------- ring --- */

export function Ring({ value, total, size = 64, tint = "blue" }: { value: number; total: number; size?: number; tint?: Tint }) {
  const pct = total > 0 ? Math.min(1, value / total) : 0;
  const r = size / 2 - 5;
  const c = 2 * Math.PI * r;
  const color = pct > 0.9 ? "var(--color-bad)" : pct > 0.75 ? "var(--color-warn)" : `var(--color-ink-${tint})`;
  return (
    <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} aria-hidden className="-rotate-90">
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" strokeWidth="7" className="stroke-fg/8" />
      <circle
        cx={size / 2}
        cy={size / 2}
        r={r}
        fill="none"
        strokeWidth="7"
        strokeLinecap="round"
        stroke={color}
        strokeDasharray={c}
        strokeDashoffset={c * (1 - pct)}
        style={{ transition: "stroke-dashoffset 0.8s cubic-bezier(0.2,0.8,0.2,1)" }}
      />
    </svg>
  );
}

/* ------------------------------------------------------------------ toast --- */

type Toast = { id: number; text: string; tone: "ok" | "bad" };
const ToastCtx = createContext<(text: string, tone?: Toast["tone"]) => void>(() => {});

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<Toast[]>([]);
  const push = useCallback((text: string, tone: Toast["tone"] = "ok") => {
    const id = Date.now() + Math.random();
    setItems((xs) => [...xs.slice(-2), { id, text, tone }]);
    setTimeout(() => setItems((xs) => xs.filter((x) => x.id !== id)), tone === "bad" ? 5000 : 2600);
  }, []);
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div aria-live="polite" className="pointer-events-none fixed inset-x-0 top-0 z-[60] flex flex-col items-center gap-2 px-4 pt-[max(env(safe-area-inset-top),12px)]">
        {items.map((t) => (
          <div
            key={t.id}
            role={t.tone === "bad" ? "alert" : "status"}
            className={clsx(
              "animate-pop pointer-events-auto flex max-w-sm items-center gap-2 rounded-2xl border px-4 py-3 text-sm font-medium shadow-pop backdrop-blur",
              t.tone === "ok" ? "border-line bg-elevated/95 text-fg" : "border-red-500/30 bg-elevated/95 text-bad"
            )}
          >
            {t.tone === "ok" ? <Check className="size-4 shrink-0 text-ok" aria-hidden /> : <X className="size-4 shrink-0" aria-hidden />}
            {t.text}
          </div>
        ))}
      </div>
    </ToastCtx.Provider>
  );
}

export const useToast = () => useContext(ToastCtx);
