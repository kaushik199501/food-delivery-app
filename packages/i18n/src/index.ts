import { fill, type Locale, type MessageKey, opensAtText, type Vars } from "./format";
import bn from "./locales/bn.json";
import en from "./locales/en.json";
import hi from "./locales/hi.json";

export * from "./format";

const catalogs: Record<Locale, Record<string, string>> = { en, bn, hi };

/**
 * Looks up key in locale and fills {placeholders}. Falls back to English
 * when a translation is missing, and to the key itself as a last resort.
 */
export function translate(locale: Locale, key: MessageKey, vars?: Vars): string {
  return fill(locale, catalogs[locale][key] ?? en[key] ?? key, vars);
}

/** Returns a t() bound to one locale. */
export function createTranslator(locale: Locale) {
  return (key: MessageKey, vars?: Vars) => translate(locale, key, vars);
}

/** One language's texts whose keys start with one of the prefixes ("cart", "order"). */
export function messagesFor(locale: Locale, prefixes: readonly string[]): Record<string, string> {
  const want = new Set(prefixes);
  return Object.fromEntries(
    Object.keys(en)
      .filter((k) => want.has(k.slice(0, k.indexOf("."))))
      .map((k) => [k, translate(locale, k as MessageKey)]),
  );
}

/**
 * "Opens at 7:00 pm", "Opens tomorrow at 11:00 am" or "Opens Friday at 6:00 pm",
 * in Kolkata time whatever the phone's time zone.
 */
export function formatOpensAt(locale: Locale, opensAt: string | Date, now: Date = new Date()): string {
  const { key, vars } = opensAtText(locale, opensAt, now);
  return translate(locale, key, vars);
}
