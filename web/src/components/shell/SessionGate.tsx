"use client";

import { CheckCircle2, LogIn } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui";
import { NetworkError, loginUrl, onSessionExpired, refreshSession } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { Logo, Wordmark } from "./Logo";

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
    <main className="pb-safe mx-auto flex min-h-dvh max-w-lg flex-col">
      <section className="brand-hero pt-safe relative overflow-hidden rounded-b-[36px] px-6 pt-10 pb-12 text-center text-white">
        <div className="animate-pop">
          <Logo className="mx-auto size-20 shadow-pop" priority />
          <Wordmark className="mx-auto mt-6 h-8" priority onDark />
          <p className="mt-3 text-[15px] text-white/80">{m.app.tagline}</p>
        </div>
      </section>
      <div className="flex flex-1 flex-col px-6 pt-8">
        {state === "checking" && (
          <div className="flex items-center justify-center gap-3 text-[15px] text-fg-subtle" role="status">
            <span className="size-2.5 animate-pulse rounded-full bg-primary-500" />
            {m.auth.checking}
          </div>
        )}
        {state === "signed-out" && (
          <div className="animate-rise">
            <ul className="space-y-3">
              {[m.auth.feature1, m.auth.feature2, m.auth.feature3].map((f) => (
                <li key={f} className="flex items-start gap-3 text-[15px] text-fg-muted">
                  <CheckCircle2 className="mt-0.5 size-5 shrink-0 text-ok" aria-hidden /> {f}
                </li>
              ))}
            </ul>
            <p className="mt-6 text-[14px] text-fg-faint">{m.auth.signInHint}</p>
            <Button size="lg" className="mt-4 w-full" icon={<LogIn className="size-5" />} onClick={() => window.location.assign(loginUrl())}>
              {m.auth.signIn}
            </Button>
          </div>
        )}
        {state === "offline" && (
          <div className="animate-rise text-center">
            <p className="font-semibold">{m.offline.title}</p>
            <p className="mt-1 text-sm text-fg-faint">{m.offline.hint}</p>
          </div>
        )}
      </div>
    </main>
  );
}
