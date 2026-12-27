import { createTranslator, type Locale, type MessageKey, pickLocale, type Vars } from "@fd/i18n";
import { getLocales } from "expo-localization";
import * as SecureStore from "expo-secure-store";
import { createContext, type ReactNode, useContext, useEffect, useMemo, useState } from "react";

const KEY = "settings.locale";

type I18n = {
  locale: Locale;
  setLocale: (l: Locale) => void;
  t: (key: MessageKey, vars?: Vars) => string;
};

const Ctx = createContext<I18n | null>(null);

/** Starts in the phone's language (Bengali, Hindi or English) and remembers the user's choice. */
export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(() => pickLocale(getLocales().map((l) => l.languageTag)));

  useEffect(() => {
    SecureStore.getItemAsync(KEY).then((saved) => {
      if (saved === "en" || saved === "bn" || saved === "hi") setLocaleState(saved);
    });
  }, []);

  const value = useMemo<I18n>(
    () => ({
      locale,
      setLocale: (l) => {
        setLocaleState(l);
        SecureStore.setItemAsync(KEY, l).catch(() => {});
      },
      t: createTranslator(locale),
    }),
    [locale],
  );
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useI18n(): I18n {
  const v = useContext(Ctx);
  if (!v) throw new Error("useI18n outside I18nProvider");
  return v;
}
