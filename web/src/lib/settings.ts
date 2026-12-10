/**
 * Preferences shared by server and client code: the language and theme cookies
 * (common to every *.xosting.net site) and the pre-paint theme script. No
 * "use client" here, so the root layout can read them while rendering.
 */

export const locales = ["uz", "ru", "en"] as const;
export type Locale = (typeof locales)[number];
export const LANG_COOKIE = "xosting-lang";

export function isLocale(v: string | undefined | null): v is Locale {
  return !!v && (locales as readonly string[]).includes(v);
}

export const THEME_COOKIE = "xosting-theme";

/** Runs before paint so the page never flashes the wrong theme. */
export const THEME_SCRIPT = `(function(){try{var m=document.cookie.match(/(?:^|; )xosting-theme=(light|dark)/);var t=m?m[1]:"light";document.documentElement.dataset.theme=t;var c=document.querySelector('meta[name="theme-color"]');if(c)c.content=t==="dark"?"#0b0f17":"#f4f5f7"}catch(e){}})();`;
