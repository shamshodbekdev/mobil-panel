/**
 * API client.
 *
 * Session model (shared with my.xosting.net):
 *  - the refresh token lives in an HttpOnly cookie on api.xosting.net that
 *    JavaScript cannot read; signing in once on xosting.net signs in here too;
 *  - the short-lived access token is kept in memory only and sent as a Bearer
 *    token to this site's own /api/... routes (the mobile panel gateway);
 *  - a 401 refreshes the token once and repeats the request; concurrent 401s
 *    wait for the same refresh.
 */

const trimSlash = (value: string) => value.replace(/\/+$/, "");

/** Platform API: only used for the session (refresh, logout) */
export const PLATFORM_API = trimSlash(process.env.NEXT_PUBLIC_API_URL || "https://api.xosting.net");
export const AUTH_URL = trimSlash(process.env.NEXT_PUBLIC_AUTH_URL || "https://auth.xosting.net");
export const DASHBOARD_URL = trimSlash(process.env.NEXT_PUBLIC_DASHBOARD_URL || "https://my.xosting.net");

const CLIENT = "customer";
const REFRESH_SKEW_MS = 30_000;
const REFRESH_RETRIES = [1500, 4000, 10000];

export class ApiError extends Error {
  constructor(
    public readonly status: number,
    public readonly code: string,
    message: string,
    public readonly details?: Record<string, string>
  ) {
    super(message);
    this.name = "ApiError";
  }
}

export class NetworkError extends Error {
  constructor() {
    super("network_error");
    this.name = "NetworkError";
  }
}

export class SessionExpiredError extends ApiError {
  constructor() {
    super(401, "session_expired", "Session expired");
    this.name = "SessionExpiredError";
  }
}

/* ------------------------------------------------------------------ token --- */

let accessToken: string | null = null;
let accessExpiresAt = 0;
let refreshing: Promise<string | null> | null = null;
const expiredListeners = new Set<() => void>();

export function onSessionExpired(listener: () => void) {
  expiredListeners.add(listener);
  return () => {
    expiredListeners.delete(listener);
  };
}

export function decodeExpiry(token: string): number {
  try {
    const payload = JSON.parse(atob(token.split(".")[1].replace(/-/g, "+").replace(/_/g, "/")));
    return typeof payload.exp === "number" ? payload.exp * 1000 : 0;
  } catch {
    return 0;
  }
}

function setAccessToken(token: string | null) {
  accessToken = token;
  accessExpiresAt = token ? decodeExpiry(token) : 0;
}

async function send(url: string, init: RequestInit): Promise<Response> {
  try {
    return await fetch(url, init);
  } catch (error) {
    if (error instanceof DOMException && error.name === "AbortError") throw error;
    throw new NetworkError();
  }
}

async function failure(response: Response): Promise<ApiError> {
  const body = await response.json().catch(() => null);
  return new ApiError(
    response.status,
    body?.error?.code ?? "error",
    body?.error?.message ?? response.statusText,
    body?.error?.details
  );
}

export function refreshSession(): Promise<string | null> {
  refreshing ??= (async () => {
    try {
      for (let attempt = 0; ; attempt++) {
        const response = await send(`${PLATFORM_API}/api/v1/auth/token/refresh`, {
          method: "POST",
          credentials: "include",
          headers: { "Content-Type": "application/json", Accept: "application/json" },
          body: JSON.stringify({ client: CLIENT }),
        });
        if (response.ok) {
          const data = (await response.json()) as { access: string };
          setAccessToken(data.access);
          return data.access;
        }
        if (response.status === 401 || response.status === 403) {
          setAccessToken(null);
          return null;
        }
        const transient = response.status === 429 || response.status >= 500;
        if (!transient || attempt >= REFRESH_RETRIES.length) throw await failure(response);
        await new Promise((resolve) => setTimeout(resolve, REFRESH_RETRIES[attempt]));
      }
    } finally {
      refreshing = null;
    }
  })();
  return refreshing;
}

async function validToken(): Promise<string | null> {
  if (accessToken && Date.now() < accessExpiresAt - REFRESH_SKEW_MS) return accessToken;
  return refreshSession();
}

/** The current access token's claims (for the header avatar). */
export function currentClaims(): { email?: string; sub?: string } {
  if (!accessToken) return {};
  try {
    return JSON.parse(atob(accessToken.split(".")[1].replace(/-/g, "+").replace(/_/g, "/")));
  } catch {
    return {};
  }
}

/* ---------------------------------------------------------------- request --- */

export type Query = Record<string, string | number | boolean | undefined | null>;

export interface RequestOptions {
  method?: "GET" | "POST" | "PUT" | "PATCH" | "DELETE";
  body?: unknown;
  query?: Query;
  /** a raw body (file upload); sent as is */
  raw?: Blob;
  signal?: AbortSignal;
  responseType?: "json" | "response";
}

export function buildUrl(path: string, query?: Query) {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query ?? {})) {
    if (value !== undefined && value !== null && value !== "") params.set(key, String(value));
  }
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
}

async function once<T>(path: string, options: RequestOptions, token: string): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json", Authorization: `Bearer ${token}` };
  let body: BodyInit | undefined;
  if (options.raw) {
    body = options.raw;
    headers["Content-Type"] = "application/octet-stream";
  } else if (options.body !== undefined) {
    body = JSON.stringify(options.body);
    headers["Content-Type"] = "application/json";
  }
  const response = await send(buildUrl(path, options.query), {
    method: options.method ?? "GET",
    headers,
    body,
    signal: options.signal,
    cache: "no-store",
  });
  if (!response.ok) throw await failure(response);
  if (options.responseType === "response") return response as T;
  if (response.status === 204) return undefined as T;
  const text = await response.text();
  return (text ? JSON.parse(text) : undefined) as T;
}

/** Authenticated request to this site's API. */
export async function api<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const token = await validToken();
  if (!token) {
    expiredListeners.forEach((l) => l());
    throw new SessionExpiredError();
  }
  try {
    return await once<T>(path, options, token);
  } catch (error) {
    if (!(error instanceof ApiError) || error.status !== 401) throw error;
    const fresh = await refreshSession();
    if (!fresh) {
      expiredListeners.forEach((l) => l());
      throw new SessionExpiredError();
    }
    return once<T>(path, options, fresh);
  }
}

/**
 * Upload with progress. fetch() cannot report upload progress, so this one
 * request uses XMLHttpRequest; the body streams straight to the file service.
 */
export async function upload(
  path: string,
  query: Query,
  file: Blob,
  onProgress: (fraction: number) => void,
  signal?: AbortSignal
): Promise<void> {
  const attempt = (token: string) =>
    new Promise<void>((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      xhr.open("PUT", buildUrl(path, query));
      xhr.setRequestHeader("Authorization", `Bearer ${token}`);
      xhr.setRequestHeader("Content-Type", "application/octet-stream");
      xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(e.loaded / e.total);
      xhr.onload = () => {
        if (xhr.status >= 200 && xhr.status < 300) return resolve();
        let body: { error?: { code?: string; message?: string; details?: Record<string, string> } } | null = null;
        try {
          body = JSON.parse(xhr.responseText);
        } catch {
          /* not JSON */
        }
        reject(new ApiError(xhr.status, body?.error?.code ?? "error", body?.error?.message ?? xhr.statusText));
      };
      xhr.onerror = () => reject(new NetworkError());
      xhr.onabort = () => reject(new DOMException("aborted", "AbortError"));
      signal?.addEventListener("abort", () => xhr.abort(), { once: true });
      xhr.send(file);
    });

  const token = await validToken();
  if (!token) throw new SessionExpiredError();
  try {
    await attempt(token);
  } catch (error) {
    if (!(error instanceof ApiError) || error.status !== 401) throw error;
    const fresh = await refreshSession();
    if (!fresh) throw new SessionExpiredError();
    await attempt(fresh);
  }
}

export async function logout() {
  try {
    const token = await validToken();
    await send(`${PLATFORM_API}/api/v1/auth/logout`, {
      method: "POST",
      credentials: "include",
      headers: {
        "Content-Type": "application/json",
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
      },
      body: JSON.stringify({ client: CLIENT }),
    });
  } catch {
    /* local state is cleared anyway */
  } finally {
    setAccessToken(null);
  }
}

export function loginUrl(): string {
  const next = typeof window === "undefined" ? "" : encodeURIComponent(window.location.href);
  return `${AUTH_URL}/?next=${next}`;
}
