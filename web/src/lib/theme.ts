"use client";

import { useCallback, useSyncExternalStore } from "react";
import { writeSharedPref } from "./prefs";

export type Theme = "light" | "dark";
export const THEME_COOKIE = "xosting-theme";

/** Runs before paint so the page never flashes the wrong theme. */
export const THEME_SCRIPT = `(function(){try{var m=document.cookie.match(/(?:^|; )xosting-theme=(light|dark)/);var t=m?m[1]:"light";document.documentElement.dataset.theme=t;var c=document.querySelector('meta[name="theme-color"]');if(c)c.content=t==="dark"?"#0b0f17":"#f7f7f8"}catch(e){}})();`;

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
    if (meta) meta.setAttribute("content", t === "dark" ? "#0b0f17" : "#f7f7f8");
    writeSharedPref(THEME_COOKIE, t);
  }, []);
  return [theme, set];
}
