"use client";

import { LogIn } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui";
import { NetworkError, loginUrl, onSessionExpired, refreshSession } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { Logo } from "./Logo";

type State = "checking" | "ready" | "signed-out" | "offline";

/**
 * Opens the session from the shared refresh cookie before any screen loads
 * data, and returns to the sign-in screen whenever the session ends.
 */
export function SessionGate({ children }: { children: React.ReactNode }) {
  const { m } = useI18n();
  const [state, setState] = useState<State>("checking");

  useEffect(() => {
    let alive = true;
    const check = () =>
      refreshSession()
        .then((token) => alive && setState(token ? "ready" : "signed-out"))
        .catch((e) => alive && setState(e instanceof NetworkError ? "offline" : "signed-out"));
    void check();
    const off = onSessionExpired(() => setState("signed-out"));
    const online = () => setState((s) => (s === "offline" ? (void check(), "checking") : s));
    window.addEventListener("online", online);
    return () => {
      alive = false;
      off();
      window.removeEventListener("online", online);
    };
  }, []);

  if (state === "ready") return <>{children}</>;

  return (
    <main className="pt-safe pb-safe relative flex min-h-dvh flex-col items-center justify-center overflow-hidden px-6 text-center">
      <div aria-hidden className="pointer-events-none absolute -top-40 left-1/2 h-96 w-96 -translate-x-1/2 rounded-full bg-primary-500/20 blur-3xl" />
      <div aria-hidden className="pointer-events-none absolute -bottom-40 -right-20 h-80 w-80 rounded-full bg-violet-500/15 blur-3xl" />
      <div className="animate-pop relative">
        <Logo className="mx-auto h-14 w-14" />
        <h1 className="mt-5 text-2xl font-extrabold tracking-tight">{m.app.name}</h1>
        <p className="mt-1 text-fg-faint">{m.app.tagline}</p>
      </div>
      {state === "checking" && (
        <div className="relative mt-10 flex items-center gap-3 text-sm text-fg-subtle" role="status">
          <span className="size-2 animate-pulse rounded-full bg-primary-500" />
          {m.auth.checking}
        </div>
      )}
      {state === "signed-out" && (
        <div className="animate-rise relative mt-10 w-full max-w-xs">
          <p className="text-sm text-fg-muted">{m.auth.signInHint}</p>
          <Button size="lg" className="mt-6 w-full" icon={<LogIn className="size-5" />} onClick={() => window.location.assign(loginUrl())}>
            {m.auth.signIn}
          </Button>
        </div>
      )}
      {state === "offline" && (
        <div className="animate-rise relative mt-10 max-w-xs">
          <p className="font-semibold">{m.offline.title}</p>
          <p className="mt-1 text-sm text-fg-faint">{m.offline.hint}</p>
        </div>
      )}
    </main>
  );
}
