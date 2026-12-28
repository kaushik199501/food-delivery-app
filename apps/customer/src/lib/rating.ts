import type { MessageKey } from "@fd/i18n";

/** What each star means, said out loud by screen readers and shown under the stars. */
export const STAR_WORDS: MessageKey[] = ["rate.star1", "rate.star2", "rate.star3", "rate.star4", "rate.star5"];

const GOOD_FOOD = ["tasty", "good_portion", "well_packed", "fresh", "hot"];
const BAD_FOOD = ["cold", "small_portion", "too_spicy", "too_oily", "stale"];
const GOOD_RIDE = ["on_time", "polite", "careful"];
const BAD_RIDE = ["late", "rude", "spilled"];

/** Quick tags that fit the stars given: praise for 4–5, problems for 1–3. Only tags the server offers. */
export function tagsFor(kind: "food" | "delivery", stars: number, offered: string[]): string[] {
  if (stars <= 0) return [];
  const pool = kind === "food" ? (stars >= 4 ? GOOD_FOOD : BAD_FOOD) : stars >= 4 ? GOOD_RIDE : BAD_RIDE;
  return pool.filter((t) => offered.includes(t));
}

/** Drop picked tags that no longer fit after the stars change. */
export function keepFitting(picked: string[], fitting: string[]): string[] {
  return picked.filter((t) => fitting.includes(t));
}

export function toggle(list: string[], tag: string): string[] {
  return list.includes(tag) ? list.filter((t) => t !== tag) : [...list, tag];
}

/** The i18n key for a tag ("rate.tag.good_portion"). */
export const tagKey = (tag: string) => `rate.tag.${tag}` as MessageKey;

/** Whole rupees typed by the customer, as paise; null when it isn't a usable tip. */
export function tipPaise(text: string, maxPaise: number): number | null {
  const t = text.trim();
  if (!/^\d{1,5}$/.test(t)) return null;
  const p = Number(t) * 100;
  return p >= 100 && p <= maxPaise ? p : null;
}
