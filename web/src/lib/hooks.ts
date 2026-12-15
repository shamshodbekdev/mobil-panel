"use client";

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { useToast } from "@/components/ui";
import { ApiError, NetworkError, SessionExpiredError, api, type RequestOptions } from "./api";
import { useI18n } from "./i18n";
import type { Messages } from "@/messages/en";

/** The message a person should see for an error. */
export function errorText(error: unknown, m: Messages): string {
  if (error instanceof NetworkError) return m.errors.network;
  if (error instanceof ApiError) {
    const known = (m.errors as unknown as Record<string, unknown>)[error.code];
    // a field the screen does not show (a switch, the whole request): add the panel's reason
    if (typeof known === "string" && error.code === "validation_error" && error.details) {
      const first = Object.values(error.details)[0];
      if (typeof first === "string" && first) return `${known} ${first}`;
    }
    if (typeof known === "string") return known;
    // ISPmanager's own explanation is better than a generic line
    if (error.code === "panel_error" && error.message) return error.message;
    if (error.details) {
      const first = Object.values(error.details)[0];
      if (typeof first === "string") return first;
    }
  }
  return m.errors.generic;
}

/** Field-level messages of a validation error. */
export function fieldErrors(error: unknown): Record<string, string> {
  return error instanceof ApiError && error.code === "validation_error" && error.details ? error.details : {};
}

export interface Resource<T> {
  data: T | undefined;
  error: unknown;
  loading: boolean;
  reload: () => Promise<void>;
  mutate: (fn: (prev: T | undefined) => T | undefined) => void;
}

interface Loaded<T> {
  /** which request (key and reload count) this result belongs to */
  key: string;
  data: T | undefined;
  error: unknown;
}

/**
 * GET a resource. The request is identified by path and query; previous data
 * stays visible while a new request or a reload is in flight.
 */
export function useResource<T>(path: string | null, options?: Pick<RequestOptions, "query">): Resource<T> {
  const query = JSON.stringify(options?.query ?? {});
  const [tick, setTick] = useState(0);
  const [state, setState] = useState<Loaded<T>>({ key: "", data: undefined, error: undefined });
  const waiters = useRef<(() => void)[]>([]);
  const key = path === null ? null : `${path}?${query}#${tick}`;

  useEffect(() => {
    if (path === null || key === null) return;
    let alive = true;
    api<T>(path, { query: JSON.parse(query) })
      .then((data) => alive && setState({ key, data, error: undefined }))
      .catch((error) => {
        if (alive && !(error instanceof SessionExpiredError)) setState((s) => ({ key, data: s.data, error }));
      })
      .finally(() => {
        if (!alive) return;
        const done = waiters.current;
        waiters.current = [];
        done.forEach((resolve) => resolve());
      });
    return () => {
      alive = false;
    };
  }, [key, path, query]);

  const reload = useCallback(
    () =>
      new Promise<void>((resolve) => {
        waiters.current.push(resolve);
        setTick((t) => t + 1);
      }),
    []
  );
  const mutate = useCallback(
    (fn: (prev: T | undefined) => T | undefined) => setState((s) => ({ ...s, data: fn(s.data) })),
    []
  );
  return { data: state.data, error: state.error, loading: key !== null && state.key !== key, reload, mutate };
}

/** Runs an action, showing success or the error as a toast. */
export function useAction() {
  const toast = useToast();
  const { m } = useI18n();
  return useCallback(
    async <T,>(fn: () => Promise<T>, success?: string): Promise<{ ok: true; value: T } | { ok: false; error: unknown }> => {
      try {
        const value = await fn();
        if (success) toast(success);
        return { ok: true, value };
      } catch (error) {
        if (!(error instanceof SessionExpiredError)) toast(errorText(error, m), "bad");
        return { ok: false, error };
      }
    },
    [toast, m]
  );
}

function subscribeOnline(cb: () => void) {
  window.addEventListener("online", cb);
  window.addEventListener("offline", cb);
  return () => {
    window.removeEventListener("online", cb);
    window.removeEventListener("offline", cb);
  };
}

export function useOnline(): boolean {
  return useSyncExternalStore(subscribeOnline, () => navigator.onLine, () => true);
}
