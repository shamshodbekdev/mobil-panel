"use client";

import { useCallback, useSyncExternalStore } from "react";
import { writeSharedPref } from "./prefs";
import { THEME_COOKIE } from "./settings";

export type Theme = "light" | "dark";

function subscribe(cb: () => void) {
  const obs = new MutationObserver(cb);
  obs.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
  return () => obs.disconnect();
}

export function useTheme(): [Theme, (t: Theme) => void] {
  const theme = useSyncExternalStore(
    subscribe,
    () => (document.documentElement.dataset.theme === "dark" ? "dark" : "light"),
    () => "light"
  ) as Theme;
  const set = useCallback((t: Theme) => {
    document.documentElement.dataset.theme = t;
    const meta = document.querySelector('meta[name="theme-color"]');
    if (meta) meta.setAttribute("content", t === "dark" ? "#0b0f17" : "#f4f5f7");
    writeSharedPref(THEME_COOKIE, t);
  }, []);
  return [theme, set];
}
