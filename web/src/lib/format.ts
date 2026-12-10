import type { Locale } from "./settings.ts";

const units = ["B", "KB", "MB", "GB", "TB"];

/** 1536 -> "1.5 KB" */
export function bytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return "—";
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${i === 0 ? v : v.toFixed(v < 10 ? 1 : 0)} ${units[i]}`;
}

/** megabytes -> readable */
export function megabytes(mb: number): string {
  return bytes(mb * 1024 * 1024);
}

const tags: Record<Locale, string> = { uz: "uz-UZ", ru: "ru-RU", en: "en-GB" };

export function relativeTime(iso: string, locale: Locale, now = Date.now()): string {
  const t = new Date(iso).getTime();
  if (!Number.isFinite(t)) return "";
  const diff = Math.round((t - now) / 1000);
  const abs = Math.abs(diff);
  if (locale === "uz" && abs < 86400 * 30) return uzbekRelative(diff);
  const rtf = new Intl.RelativeTimeFormat(tags[locale], { numeric: "auto" });
  if (abs < 60) return rtf.format(diff, "second");
  if (abs < 3600) return rtf.format(Math.round(diff / 60), "minute");
  if (abs < 86400) return rtf.format(Math.round(diff / 3600), "hour");
  if (abs < 86400 * 30) return rtf.format(Math.round(diff / 86400), "day");
  return new Date(iso).toLocaleDateString(tags[locale], { day: "numeric", month: "short", year: "numeric" });
}

/**
 * Browsers ship thin Uzbek data for Intl.RelativeTimeFormat ("-7 s"), so
 * Uzbek is written out by hand: "hozirgina", "5 daqiqa oldin", "kecha".
 */
function uzbekRelative(diff: number): string {
  const abs = Math.abs(diff);
  if (abs < 45) return "hozirgina";
  const [n, unit] =
    abs < 3600 ? [Math.max(1, Math.round(abs / 60)), "daqiqa"] : abs < 86400 ? [Math.round(abs / 3600), "soat"] : [Math.round(abs / 86400), "kun"];
  if (unit === "kun" && n === 1) return diff < 0 ? "kecha" : "ertaga";
  return diff < 0 ? `${n} ${unit} oldin` : `${n} ${unit}dan keyin`;
}

export function dateTime(iso: string, locale: Locale): string {
  return new Date(iso).toLocaleString(tags[locale], {
    day: "numeric",
    month: "short",
    hour: "2-digit",
    minute: "2-digit",
  });
}

/** Path helpers for the file manager. Paths always start with "/". */
export function joinPath(dir: string, name: string): string {
  return `${dir.replace(/\/+$/, "")}/${name}`.replace(/^\/*/, "/");
}

export function parentPath(p: string): string {
  const parts = p.split("/").filter(Boolean);
  parts.pop();
  return `/${parts.join("/")}`;
}

export function baseName(p: string): string {
  return p.split("/").filter(Boolean).pop() ?? "";
}

/** A name a user typed for a new file or folder. */
export function validName(name: string): boolean {
  return name.length > 0 && name.length <= 255 && name !== "." && name !== ".." && !/[/\0]/.test(name);
}

const textExt =
  /\.(php|phtml|html?|css|scss|js|mjs|cjs|ts|tsx|jsx|json|xml|txt|md|ini|conf|env|htaccess|yml|yaml|sql|py|rb|sh|log|csv|svg|twig|blade\.php|vue|lock|toml)$/i;

export function isEditable(name: string): boolean {
  return textExt.test(name) || name.startsWith(".");
}

export function isArchive(name: string): boolean {
  return /\.(zip|tar|tar\.gz|tgz)$/i.test(name);
}

/** A strong password the servers accept: upper, lower, digits, symbols. */
export function generatePassword(length = 16): string {
  const sets = ["ABCDEFGHJKLMNPQRSTUVWXYZ", "abcdefghijkmnopqrstuvwxyz", "23456789", "-_.!@#%+="];
  const all = sets.join("");
  const random = new Uint32Array(length);
  crypto.getRandomValues(random);
  const chars = Array.from(random, (r, i) => (i < sets.length ? sets[i] : all)[r % (i < sets.length ? sets[i] : all).length]);
  // shuffle so the guaranteed characters are not always first
  const order = new Uint32Array(length);
  crypto.getRandomValues(order);
  for (let i = length - 1; i > 0; i--) {
    const j = order[i] % (i + 1);
    [chars[i], chars[j]] = [chars[j], chars[i]];
  }
  return chars.join("");
}

/** Mirrors the panel's password policy for instant feedback. */
export function passwordProblem(p: string): "short" | "long" | "charset" | "mix" | null {
  if (p.length < 10) return "short";
  if (p.length > 64) return "long";
  if (/[^\x21-\x7e]/.test(p)) return "charset";
  if (!/[a-z]/.test(p) || !/[A-Z]/.test(p) || !/[0-9]/.test(p)) return "mix";
  return null;
}

/** Human readable crontab presets. */
export const cronPresets = [
  { key: "every5", schedule: "*/5 * * * *" },
  { key: "every15", schedule: "*/15 * * * *" },
  { key: "hourly", schedule: "0 * * * *" },
  { key: "daily", schedule: "0 3 * * *" },
  { key: "weekly", schedule: "0 4 * * 1" },
  { key: "monthly", schedule: "0 5 1 * *" },
] as const;

export function validSchedule(s: string): boolean {
  const parts = s.trim().split(/\s+/);
  return parts.length === 5 && parts.every((p) => /^[0-9*/,-]{1,40}$/.test(p));
}
