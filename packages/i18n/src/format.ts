import type en from "./locales/en.json";

/**
 * Formatting without the translated texts. The website imports this file on
 * its own ("@fd/i18n/format") so its pages carry one language, not three.
 */
export const locales = ["en", "bn", "hi"] as const;
export type Locale = (typeof locales)[number];
export type MessageKey = keyof typeof en;
export type Vars = Record<string, string | number>;

/** Native names, for the language picker. */
export const localeNames: Record<Locale, string> = { en: "English", bn: "বাংলা", hi: "हिन्दी" };

/** BCP 47 tags with the Indian region, so numbers use lakh/crore grouping. */
const intlTag: Record<Locale, string> = { en: "en-IN", bn: "bn-IN", hi: "hi-IN" };

/** Fills {placeholders} in a translated text. */
export function fill(locale: Locale, template: string, vars?: Vars): string {
  if (!vars) return template;
  return template.replace(/\{(\w+)\}/g, (match, name: string) => {
    const v = vars[name];
    if (v === undefined) return match;
    return typeof v === "number" ? formatNumber(locale, v) : v;
  });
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

const IST_MS = 330 * 60_000;

/** The text key and values for "Opens at 7:00 pm", in Kolkata time whatever the device's time zone. */
export function opensAtText(locale: Locale, opensAt: string | Date, now: Date = new Date()): { key: MessageKey; vars: Vars } {
  const at = new Date(new Date(opensAt).getTime() + IST_MS); // shifted: read with UTC getters
  const today = new Date(now.getTime() + IST_MS);
  const dayDiff = Math.round(
    (Date.UTC(at.getUTCFullYear(), at.getUTCMonth(), at.getUTCDate()) -
      Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate())) / 86_400_000,
  );
  const time = new Intl.DateTimeFormat(intlTag[locale], { hour: "numeric", minute: "2-digit", timeZone: "UTC" }).format(at);
  if (dayDiff <= 0) return { key: "open.opensToday", vars: { time } };
  if (dayDiff === 1) return { key: "open.opensTomorrow", vars: { time } };
  const day = new Intl.DateTimeFormat(intlTag[locale], { weekday: "long", timeZone: "UTC" }).format(at);
  return { key: "open.opensOn", vars: { day, time } };
}

/** Picks a supported locale from device preferences such as ["bn-IN", "en-GB"]. */
export function pickLocale(preferred: readonly string[]): Locale {
  for (const tag of preferred) {
    const lang = tag.toLowerCase().split("-")[0];
    if ((locales as readonly string[]).includes(lang ?? "")) return lang as Locale;
  }
  return "en";
}
