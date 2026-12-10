/**
 * Telegram Bot API calls for the webhook screen. They go from the phone
 * straight to api.telegram.org: the bot token never reaches xosting.net
 * servers and is kept in memory only, like on bot.xosting.net.
 */

const API = "https://api.telegram.org/bot";

export interface BotInfo {
  id: number;
  first_name: string;
  username: string;
}

export interface WebhookInfo {
  url: string;
  pending_update_count: number;
  ip_address?: string;
  last_error_date?: number;
  last_error_message?: string;
  max_connections?: number;
}

export class TelegramError extends Error {
  /** Telegram's error_code, 0 when the request did not reach Telegram */
  readonly code: number;

  constructor(message: string, code: number) {
    super(message);
    this.name = "TelegramError";
    this.code = code;
  }
}

/** The token @BotFather gives: "<bot id>:<secret>". Spaces from copy-paste are ignored. */
export function normalizeToken(v: string): string {
  return v.replace(/\s+/g, "").replace(/^bot(?=\d)/i, "");
}

export function validToken(token: string): boolean {
  return /^\d{5,15}:[A-Za-z0-9_-]{30,64}$/.test(token);
}

/** Telegram delivers webhooks over HTTPS to ports 443, 80, 88 and 8443 only. */
export function webhookUrlProblem(raw: string): "format" | "https" | "port" | null {
  let u: URL;
  try {
    u = new URL(raw);
  } catch {
    return "format";
  }
  if (u.protocol !== "https:") return "https";
  if (!u.hostname.includes(".") || u.username || u.password) return "format";
  if (u.port && !["443", "80", "88", "8443"].includes(u.port)) return "port";
  return null;
}

/** https://<site><path>, with exactly one slash between them. */
export function siteWebhookUrl(site: string, path: string): string {
  const p = path.trim().replace(/^\/*/, "/");
  return `https://${site}${p === "/" ? "/" : p}`;
}

/** secret_token: 1–256 characters of A-Z, a-z, 0-9, _ and -. */
export function generateSecret(length = 32): string {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-";
  const bytes = crypto.getRandomValues(new Uint8Array(length));
  return Array.from(bytes, (b) => alphabet[b & 63]).join("");
}

export async function callBot<T>(token: string, method: string, body?: Record<string, unknown>, fetchImpl: typeof fetch = fetch): Promise<T> {
  let response: Response;
  try {
    response = await fetchImpl(`${API}${token}/${method}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body ?? {}),
      referrerPolicy: "no-referrer",
      credentials: "omit",
    });
  } catch {
    throw new TelegramError("network", 0);
  }
  let data: { ok?: boolean; result?: T; description?: string; error_code?: number };
  try {
    data = await response.json();
  } catch {
    throw new TelegramError(`HTTP ${response.status}`, response.status);
  }
  if (!data.ok) throw new TelegramError(data.description || `HTTP ${response.status}`, data.error_code ?? response.status);
  return data.result as T;
}
