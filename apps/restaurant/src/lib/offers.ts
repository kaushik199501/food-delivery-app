import type { NewOffer, OfferLimits, OwnOffer } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

/** What the form holds: rupees, percent and days as people type them. */
export interface OfferForm {
  kind: "percent" | "flat";
  amount: string;
  cap: string;
  min: string;
  newOnly: boolean;
  each: string;
  total: string;
  starts: string;
  ends: string;
  code: string;
  /** null: still the ready-made title. */
  title: string | null;
}

export type OfferField = "amount" | "cap" | "min" | "each" | "total" | "ends" | "code" | "title";
export type Problems = Partial<Record<OfferField, { key: MessageKey; vars?: Record<string, string | number> }>>;
export type Goal = "new" | "big" | "more";

/** A calendar day in Kolkata, "2027-01-31". */
export function dayInKolkata(at: Date): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(at);
}

export function addDays(day: string, n: number): string {
  const d = new Date(`${day}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}

/** The last day counts in full, until midnight in Kolkata. */
export const endOfDay = (day: string) => new Date(`${day}T23:59:59+05:30`).toISOString();

const LETTERS = "ABCDEFGHJKLMNPQRSTUVWXYZ";

/** Codes are shared by every restaurant, so ours end in two random letters. */
export function suggestCode(amount: string, random = Math.random): string {
  const tail = [0, 1].map(() => LETTERS[Math.floor(random() * LETTERS.length)]).join("");
  return `SAVE${amount.replace(/\D/g, "")}${tail}`;
}

/** A sensible offer for what the owner is after, inside the platform's limits. */
export function forGoal(goal: Goal, l: OfferLimits, now: Date, random = Math.random): OfferForm {
  const today = dayInKolkata(now);
  const most = l.max_off_paise / 100;
  const percent = (n: number) => String(Math.min(n, l.max_percent));
  const base = { each: "3", total: "", starts: today, ends: addDays(today, Math.min(14, l.max_days) - 1), title: null };
  const f: Omit<OfferForm, "code"> =
    goal === "new"
      ? { ...base, kind: "percent", amount: percent(30), cap: String(Math.min(75, most)), min: "149", newOnly: true, each: "1" }
      : goal === "big"
        ? { ...base, kind: "flat", amount: String(Math.min(100, most)), cap: "", min: "599", newOnly: false }
        : { ...base, kind: "percent", amount: percent(20), cap: String(Math.min(80, most)), min: "199", newOnly: false };
  return { ...f, code: suggestCode(f.amount, random) };
}

const paise = (s: string) => Math.round(Number(s) * 100);
const whole = (s: string) => /^\d+$/.test(s.trim()) && Number(s) >= 1;

export function check(f: OfferForm, title: string, l: OfferLimits, now: Date): Problems {
  const p: Problems = {};
  const most = l.max_off_paise / 100;
  const amount = Number(f.amount);
  if (f.kind === "percent") {
    if (!Number.isInteger(amount) || amount < 1 || amount > l.max_percent) p.amount = { key: "rest.offer.err.value", vars: { min: "1%", max: `${l.max_percent}%` } };
    if (!(Number(f.cap) >= 10 && Number(f.cap) <= most)) p.cap = { key: "rest.offer.err.value", vars: { min: "₹10", max: `₹${most}` } };
  } else if (!(amount >= 1 && amount <= most)) {
    p.amount = { key: "rest.offer.err.value", vars: { min: "₹1", max: `₹${most}` } };
  }
  const min = Number(f.min || 0);
  if (!(min >= 0 && min <= 5000) || (f.kind === "flat" && min < amount)) p.min = { key: "rest.offer.err.min" };
  if (!f.newOnly && (!whole(f.each) || Number(f.each) > 100)) p.each = { key: "rest.offer.err.count" };
  if (f.total.trim() && !whole(f.total)) p.total = { key: "rest.offer.err.count" };
  const today = dayInKolkata(now);
  if (badEnd(f.starts, f.ends, l, now)) p.ends = { key: "rest.offer.err.ends", vars: { days: l.max_days } };
  if (!f.starts || f.starts < today) p.ends ??= { key: "rest.offer.err.ends", vars: { days: l.max_days } };
  if (!/^[A-Z0-9]{3,20}$/.test(f.code)) p.code = { key: "rest.offer.err.code" };
  const n = [...title.trim()].length;
  if (n < 3 || n > 60) p.title = { key: "rest.offer.err.title" };
  return p;
}

export function badEnd(starts: string, ends: string, l: OfferLimits, now: Date): boolean {
  const today = dayInKolkata(now);
  const from = starts > today ? starts : today;
  return !ends || ends < from || ends > addDays(from, l.max_days - 1);
}

export function toNewOffer(f: OfferForm, title: string, now: Date): NewOffer {
  return {
    code: f.code,
    title: title.trim(),
    kind: f.kind,
    value: paise(f.amount), // basis points for a percent: the same × 100
    max_discount_paise: f.kind === "percent" ? paise(f.cap) : 0,
    min_order_paise: paise(f.min || "0"),
    new_here_only: f.newOnly,
    per_user_limit: f.newOnly ? 1 : Number(f.each),
    total_limit: f.total.trim() ? Number(f.total) : null,
    starts_at: f.starts > dayInKolkata(now) ? new Date(`${f.starts}T00:00:00+05:30`).toISOString() : null,
    ends_at: endOfDay(f.ends),
  };
}

/** Which form field a server complaint belongs to. */
export const FIELD_OF: Record<string, OfferField> = {
  value: "amount",
  max_discount_paise: "cap",
  min_order_paise: "min",
  per_user_limit: "each",
  total_limit: "total",
  ends_at: "ends",
  code: "code",
  title: "title",
};

export type OfferStatus = "live" | "scheduled" | "paused" | "ended" | "used_up" | "stopped";

export function offerStatus(o: OwnOffer, now: Date): OfferStatus {
  if (o.ends_at && new Date(o.ends_at) <= now) return "ended";
  if (o.stopped) return "stopped";
  if (!o.is_active) return "paused";
  if (o.total_limit && o.uses >= o.total_limit) return "used_up";
  if (o.starts_at && new Date(o.starts_at) > now) return "scheduled";
  return "live";
}

/** A round order that shows the offer at work, and what it saves there. */
export function example(f: OfferForm): { order: number; saving: number } | undefined {
  const amount = Number(f.amount);
  if (!(amount > 0)) return undefined;
  const order = Math.max(500, Math.ceil(Number(f.min || 0) / 100) * 100);
  const saving = f.kind === "flat" ? amount : Math.min(Math.floor((order * amount) / 100), Number(f.cap) || Infinity);
  return { order: order * 100, saving: saving * 100 };
}
