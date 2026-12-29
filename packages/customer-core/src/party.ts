import type { MenuCategory, Party, PartyTerms } from "@fd/api-client";
import type { Locale, MessageKey } from "@fd/i18n/format";

// Party orders (#43): choosing a day and dishes, and reading where one stands.

const IST = "Asia/Kolkata";
const tag = (l: Locale) => `${l}-IN`;
const HOUR = 3_600_000;
export const PARTY_MIN_GUESTS = 10;
export const PARTY_MAX_GUESTS = 2000;
export const PARTY_MAX_QTY = 2000;

export type PartyDay = { key: string; name: string };
export type PartyTime = { start: string; label: string };

/** Half hours from 8 am to 11 pm on one Kolkata day (YYYY-MM-DD) that give the restaurant enough notice. */
export function partyTimes(locale: Locale, day: string, terms: Pick<PartyTerms, "min_notice_hours" | "rules">, now = new Date()): PartyTime[] {
  const first = now.getTime() + terms.min_notice_hours * HOUR;
  const last = now.getTime() + terms.rules.max_ahead_days * 24 * HOUR;
  const label = new Intl.DateTimeFormat(tag(locale), { hour: "numeric", minute: "2-digit", timeZone: IST });
  const out: PartyTime[] = [];
  for (let n = 16; n <= 46; n++) {
    const at = new Date(`${day}T${String(Math.floor(n / 2)).padStart(2, "0")}:${n % 2 ? "30" : "00"}:00+05:30`);
    if (at.getTime() >= first && at.getTime() <= last) out.push({ start: at.toISOString(), label: label.format(at) });
  }
  return out;
}

/** The days a party can be on, soonest first. */
export function partyDays(locale: Locale, terms: Pick<PartyTerms, "min_notice_hours" | "rules">, now = new Date()): PartyDay[] {
  const key = new Intl.DateTimeFormat("en-CA", { timeZone: IST });
  const name = new Intl.DateTimeFormat(tag(locale), { weekday: "short", day: "numeric", month: "short", timeZone: IST });
  const out: PartyDay[] = [];
  for (let d = 0; d <= terms.rules.max_ahead_days; d++) {
    const at = new Date(now.getTime() + d * 24 * HOUR);
    const k = key.format(at);
    if (partyTimes(locale, k, terms, now).length) out.push({ key: k, name: name.format(at) });
  }
  return out;
}

export type PartyDish = { key: string; itemId: string; variantId?: string; name: string; size: string; pricePaise: number; isVeg: boolean };

/** The menu as rows with a number each: a dish with sizes gives one row per size. */
export function partyDishes(menu: MenuCategory[]): { name: string; dishes: PartyDish[] }[] {
  return menu.map((c) => ({
    name: c.name,
    dishes: c.items.flatMap((i): PartyDish[] =>
      i.variants.length
        ? i.variants.map((v) => ({ key: `${i.id}:${v.id}`, itemId: i.id, variantId: v.id, name: i.name, size: v.name, pricePaise: v.price_paise, isVeg: i.is_veg }))
        : [{ key: i.id, itemId: i.id, name: i.name, size: "", pricePaise: i.price_paise, isVeg: i.is_veg }],
    ),
  }));
}

/** A whole number typed by a person, or null when it's empty or out of range. */
export function wholeNumber(typed: string, max: number, min = 1): number | null {
  const s = typed.replace(/[,\s]/g, "");
  if (!/^\d{1,6}$/.test(s)) return null;
  const n = Number(s);
  return n >= min && n <= max ? n : null;
}

export type PartyPicks = Record<string, string>; // dish key → number as typed

export function pickedLines(groups: { dishes: PartyDish[] }[], picks: PartyPicks): { dish: PartyDish; quantity: number }[] {
  return groups.flatMap((g) => g.dishes).flatMap((dish) => {
    const quantity = wholeNumber(picks[dish.key] ?? "", PARTY_MAX_QTY);
    return quantity ? [{ dish, quantity }] : [];
  });
}

export const pickedPaise = (lines: { dish: PartyDish; quantity: number }[]): number => lines.reduce((n, l) => n + l.dish.pricePaise * l.quantity, 0);

export type PartyForm = { start: string | null; guests: string; brings: boolean; hasAddress: boolean; lines: number; note: string };

/** The first thing still missing, or null when the request can be sent. */
export function partyNeeds(f: PartyForm): MessageKey | null {
  if (!f.start) return "party.need.time";
  if (!wholeNumber(f.guests, PARTY_MAX_GUESTS, PARTY_MIN_GUESTS)) return "party.need.guests";
  if (f.brings && !f.hasAddress) return "party.need.address";
  if (!f.lines && f.note.trim().length < 10) return "party.need.dishes";
  return null;
}

/** Someone still has to do something about it. */
export const isLiveParty = (p: Pick<Party, "status">): boolean => ["requested", "quoted", "confirmed", "paid"].includes(p.status);

/** "Sat 9 Jan, 7:00 pm" in Kolkata time. */
export function partyWhen(locale: Locale, at: string): string {
  return new Intl.DateTimeFormat(tag(locale), { weekday: "short", day: "numeric", month: "short", hour: "numeric", minute: "2-digit", timeZone: IST }).format(new Date(at));
}

/** Why a party is over, in words, or null when the status says enough. */
export function partyEnd(p: Pick<Party, "status" | "closed_by" | "quote">): MessageKey | null {
  if (p.status === "expired") return p.quote ? "party.closed.lateQuote" : "party.closed.noAnswer";
  if (p.status !== "cancelled" && p.status !== "declined") return null;
  return p.closed_by === "restaurant" || p.closed_by === "admin" || p.closed_by === "unpaid" ? `party.closed.${p.closed_by}` : null;
}

/** The cancelling rule for this moment. */
export const partyIsFree = (p: Party, now = new Date()): boolean => !!p.quote && new Date(p.quote.free_cancel_until) > now;
