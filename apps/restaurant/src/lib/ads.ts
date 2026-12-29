import type { AdCampaign, AdDayResults, AdInput, AdResults, AdRules } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

import { addDays, dayInKolkata } from "./offers";

/** What the form holds: rupees and days as people type them. */
export interface AdForm {
  bid: string;
  budget: string;
  home: boolean;
  search: boolean;
  starts: string;
  ends: string;
}
export type AdField = "bid" | "budget" | "where" | "starts" | "ends";
export type AdProblems = Partial<Record<AdField, { key: MessageKey; vars?: Record<string, string> }>>;

const GST = 0.18;
const rupee = (paise: number) => `₹${paise / 100}`;
const paise = (s: string) => Math.round(Number(s) * 100);

/** A modest start inside the rules: ₹5 a tap, ₹200 a day. */
export function newAd(r: AdRules, now: Date): AdForm {
  const bid = Math.min(Math.max(500, r.min_bid_paise), r.max_bid_paise);
  const budget = Math.min(Math.max(20000, r.min_budget_paise, 5 * bid), r.max_budget_paise);
  return { bid: String(bid / 100), budget: String(budget / 100), home: true, search: true, starts: dayInKolkata(now), ends: "" };
}

export const fromAd = (a: AdCampaign): AdForm => ({
  bid: String(a.bid_paise / 100),
  budget: String(a.daily_budget_paise / 100),
  home: a.in_home,
  search: a.in_search,
  starts: a.starts_on,
  ends: a.ends_on ?? "",
});

/** editing: the first day is settled, so only the last one is checked. */
export function checkAd(f: AdForm, r: AdRules, now: Date, editing: boolean): AdProblems {
  const p: AdProblems = {};
  const within = (v: number, min: number, max: number) => v >= min && v <= max;
  const range = (min: number, max: number) => ({ key: "rest.ad.err.amount" as const, vars: { min: rupee(min), max: rupee(max) } });
  const bid = paise(f.bid);
  const budget = paise(f.budget);
  if (!within(bid, r.min_bid_paise, r.max_bid_paise)) p.bid = range(r.min_bid_paise, r.max_bid_paise);
  if (!within(budget, r.min_budget_paise, r.max_budget_paise)) p.budget = range(r.min_budget_paise, r.max_budget_paise);
  else if (!p.bid && budget < 5 * bid) p.budget = { key: "rest.ad.err.cover" };
  if (!f.home && !f.search) p.where = { key: "rest.ad.err.where" };
  const today = dayInKolkata(now);
  if (!editing && (!f.starts || f.starts < today || f.starts > addDays(today, 90))) p.starts = { key: "rest.ad.err.start" };
  if (f.ends && (f.ends < f.starts || f.ends < today)) p.ends = { key: "rest.ad.err.dates" };
  return p;
}

export const toAdInput = (f: AdForm): Omit<AdInput, "starts_on"> => ({
  bid_paise: paise(f.bid),
  daily_budget_paise: paise(f.budget),
  in_home: f.home,
  in_search: f.search,
  ends_on: f.ends,
});

/** How far a day's budget goes, and the most the day can cost with GST. */
export function covers(f: AdForm): { taps: number; max: number } | undefined {
  const bid = paise(f.bid);
  const budget = paise(f.budget);
  if (!(bid > 0 && budget >= bid)) return undefined;
  return { taps: Math.floor(budget / bid), max: Math.round(budget * (1 + GST)) };
}

export type AdShownStatus = AdCampaign["status"] | "scheduled";

export const adStatus = (a: AdCampaign, now: Date): AdShownStatus => (a.status === "running" && a.starts_on > dayInKolkata(now) ? "scheduled" : a.status);

export function totals(days: AdDayResults[]): AdResults {
  const sum = (k: keyof AdResults) => days.reduce((n, d) => n + d[k], 0);
  return { shown: sum("shown"), clicks: sum("clicks"), spend_paise: sum("spend_paise"), orders: sum("orders"), sales_paise: sum("sales_paise") };
}
