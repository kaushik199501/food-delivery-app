import bn from "./locales/bn.json";
import en from "./locales/en.json";
import hi from "./locales/hi.json";

export const locales = ["en", "bn", "hi"] as const;
export type Locale = (typeof locales)[number];
export type MessageKey = keyof typeof en;

/** Native names, for the language picker. */
export const localeNames: Record<Locale, string> = { en: "English", bn: "বাংলা", hi: "हिन्दी" };

const catalogs: Record<Locale, Record<string, string>> = { en, bn, hi };

/** BCP 47 tags with the Indian region, so numbers use lakh/crore grouping. */
const intlTag: Record<Locale, string> = { en: "en-IN", bn: "bn-IN", hi: "hi-IN" };

export type Vars = Record<string, string | number>;

/**
 * Looks up key in locale and fills {placeholders}. Falls back to English
 * when a translation is missing, and to the key itself as a last resort.
 */
export function translate(locale: Locale, key: MessageKey, vars?: Vars): string {
  const template = catalogs[locale][key] ?? en[key] ?? key;
  if (!vars) return template;
  return template.replace(/\{(\w+)\}/g, (match, name: string) => {
    const v = vars[name];
    if (v === undefined) return match;
    return typeof v === "number" ? formatNumber(locale, v) : v;
  });
}

/** Returns a t() bound to one locale. */
export function createTranslator(locale: Locale) {
  return (key: MessageKey, vars?: Vars) => translate(locale, key, vars);
}

export function formatNumber(locale: Locale, n: number): string {
  return new Intl.NumberFormat(intlTag[locale]).format(n);
}

/** Formats integer paise as rupees, e.g. 38000 -> "₹380", 12550 -> "₹125.50". */
export function formatMoney(locale: Locale, paise: number): string {
  if (!Number.isInteger(paise)) throw new Error("formatMoney expects integer paise");
  const whole = paise % 100 === 0;
  return new Intl.NumberFormat(intlTag[locale], {
    style: "currency",
    currency: "INR",
    minimumFractionDigits: whole ? 0 : 2,
    maximumFractionDigits: 2,
  }).format(paise / 100);
}

/** Formats metres as "850 m" or "2.4 km". */
export function formatDistance(locale: Locale, metres: number): string {
  if (metres < 1000) {
    return new Intl.NumberFormat(intlTag[locale], { style: "unit", unit: "meter", maximumFractionDigits: 0 }).format(
      Math.round(metres / 10) * 10,
    );
  }
  return new Intl.NumberFormat(intlTag[locale], { style: "unit", unit: "kilometer", maximumFractionDigits: 1 }).format(
    metres / 1000,
  );
}

/** Picks a supported locale from device preferences such as ["bn-IN", "en-GB"]. */
export function pickLocale(preferred: readonly string[]): Locale {
  for (const tag of preferred) {
    const lang = tag.toLowerCase().split("-")[0];
    if ((locales as readonly string[]).includes(lang ?? "")) return lang as Locale;
  }
  return "en";
}
