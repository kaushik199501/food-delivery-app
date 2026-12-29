"use client";

import { fill, formatDistance, formatMoney, opensAtText, type Locale, type MessageKey, type Vars } from "@fd/i18n/format";
import { useRouter } from "next/navigation";
import { createContext, useContext, useMemo, type ReactNode } from "react";

import { LOCALE_COOKIE, writeCookie } from "./cookies";

interface I18n {
  locale: Locale;
  setLocale: (l: Locale) => void;
  t: (key: MessageKey, vars?: Vars) => string;
  money: (paise: number) => string;
  distance: (metres: number) => string;
  opensAt: (at: string) => string;
  /** A date in Kolkata time, whatever this computer's clock says. */
  date: (at: string, opts: Intl.DateTimeFormatOptions) => string;
}

const Ctx = createContext<I18n | null>(null);

/** The server picks the language (cookie, then the browser's preference) and sends only that one. */
export function I18nProvider({ locale, messages, children }: { locale: Locale; messages: Record<string, string>; children: ReactNode }) {
  const router = useRouter();
  const value = useMemo<I18n>(() => {
    const t = (key: MessageKey, vars?: Vars) => fill(locale, messages[key] ?? key, vars);
    return {
      locale,
      setLocale: (l) => {
        writeCookie(LOCALE_COOKIE, l);
        router.refresh(); // the server renders the page again in that language
      },
      t,
      money: (p) => formatMoney(locale, p),
      distance: (m) => formatDistance(locale, m),
      opensAt: (at) => {
        const o = opensAtText(locale, at);
        return t(o.key, o.vars);
      },
      date: (at, opts) => new Intl.DateTimeFormat(`${locale}-IN`, { timeZone: "Asia/Kolkata", ...opts }).format(new Date(at)),
    };
  }, [locale, messages, router]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useI18n(): I18n {
  const v = useContext(Ctx);
  if (!v) throw new Error("useI18n outside I18nProvider");
  return v;
}
