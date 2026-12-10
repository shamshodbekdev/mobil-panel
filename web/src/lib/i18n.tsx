"use client";

import { createContext, useCallback, useContext, useMemo, useState } from "react";
import en, { type Messages } from "@/messages/en";
import ru from "@/messages/ru";
import uz from "@/messages/uz";
import { writeSharedPref } from "./prefs";

export const locales = ["uz", "ru", "en"] as const;
export type Locale = (typeof locales)[number];
export const LANG_COOKIE = "xosting-lang";

const catalogs: Record<Locale, Messages> = { uz, ru, en };

export function isLocale(v: string | undefined | null): v is Locale {
  return !!v && (locales as readonly string[]).includes(v);
}

type Ctx = { locale: Locale; m: Messages; setLocale: (l: Locale) => void };
const I18n = createContext<Ctx | null>(null);

export function I18nProvider({ initial, children }: { initial: Locale; children: React.ReactNode }) {
  const [locale, setState] = useState<Locale>(initial);
  const setLocale = useCallback((l: Locale) => {
    setState(l);
    document.documentElement.lang = l;
    writeSharedPref(LANG_COOKIE, l);
  }, []);
  const value = useMemo(() => ({ locale, m: catalogs[locale], setLocale }), [locale, setLocale]);
  return <I18n.Provider value={value}>{children}</I18n.Provider>;
}

export function useI18n() {
  const ctx = useContext(I18n);
  if (!ctx) throw new Error("useI18n outside I18nProvider");
  return ctx;
}

/** "{count} selected" + {count: 3} -> "3 selected" */
export function fmt(template: string, vars: Record<string, string | number>): string {
  return template.replace(/\{(\w+)\}/g, (_, k) => (k in vars ? String(vars[k]) : `{${k}}`));
}
