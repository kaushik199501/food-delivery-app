"use client";

import { createTranslator, formatMoney, locales, pickLocale, type Locale, type MessageKey, type Vars } from "@fd/i18n";
import { createContext, useCallback, useContext, useEffect, useMemo, useSyncExternalStore, type ReactNode } from "react";

import { setStored, useStored } from "./stored";

interface I18n {
  locale: Locale;
  setLocale: (l: Locale) => void;
  t: (key: MessageKey, vars?: Vars) => string;
  money: (paise: number) => string;
}

const Ctx = createContext<I18n | null>(null);
const KEY = "fd.locale";
const noSubscribe = () => () => {};

export function I18nProvider({ children }: { children: ReactNode }) {
  const saved = useStored(KEY);
  // The browser's languages, read on the client only (the server renders English).
  const browser = useSyncExternalStore(noSubscribe, () => navigator.languages.join(","), () => "");
  const locale: Locale =
    saved && (locales as readonly string[]).includes(saved) ? (saved as Locale) : browser ? pickLocale(browser.split(",")) : "en";

  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  const setLocale = useCallback((l: Locale) => {
    setStored(KEY, l);
  }, []);

  const value = useMemo(() => {
    const t = createTranslator(locale);
    return { locale, setLocale, t, money: (p: number) => formatMoney(locale, p) };
  }, [locale, setLocale]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useI18n(): I18n {
  const v = useContext(Ctx);
  if (!v) throw new Error("useI18n outside I18nProvider");
  return v;
}
