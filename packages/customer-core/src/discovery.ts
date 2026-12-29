import type { Banner, CollectionKey, DietFilter } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

import { dietParam } from "./diet";

/** The home list's filters, as the user sets them with chips. */
export type ListFilters = {
  sort: "relevance" | "distance" | "rating" | "eta" | "cost_low" | "cost_high";
  rating4: boolean;
  fast: boolean;
  veg: boolean;
  budget: boolean;
  /** Only restaurants with an offer of their own. Applied on the device. */
  offers: boolean;
  /** Only restaurants with a dish that fits all of these. */
  diets: DietFilter[];
  cuisine?: string;
  collection?: CollectionKey;
};

export const NO_FILTERS: ListFilters = { sort: "relevance", rating4: false, fast: false, veg: false, budget: false, offers: false, diets: [] };

export const SORTS: ListFilters["sort"][] = ["relevance", "distance", "rating", "eta", "cost_low", "cost_high"];

/** Query parameters for GET /v1/restaurants. */
export function filterQuery(f: ListFilters) {
  return {
    ...(f.sort !== "relevance" ? { sort: f.sort } : {}),
    ...(f.rating4 ? { min_rating: 4 } : {}),
    ...(f.fast ? { max_eta: 30 } : {}),
    ...(f.veg ? { veg: "1" as const } : {}),
    ...(f.budget ? { max_cost_paise: 300_00 } : {}),
    ...(f.diets.length ? { diet: dietParam(f.diets) } : {}),
    ...(f.cuisine ? { cuisine: f.cuisine } : {}),
    ...(f.collection ? { collection: f.collection } : {}),
  };
}

/** How many filters are on (for "Clear (3)"). */
export function activeCount(f: ListFilters): number {
  return [f.sort !== "relevance", f.rating4, f.fast, f.veg, f.budget, f.offers, !!f.cuisine, !!f.collection].filter(Boolean).length + f.diets.length;
}

/** What tapping a banner does. */
export type BannerAction =
  | { kind: "restaurant"; id: string }
  | { kind: "filters"; filters: ListFilters }
  | { kind: "search"; q: string };

export function bannerAction(b: Pick<Banner, "target_kind" | "target">): BannerAction {
  switch (b.target_kind) {
    case "restaurant":
      return { kind: "restaurant", id: b.target };
    case "cuisine":
      return { kind: "filters", filters: { ...NO_FILTERS, cuisine: b.target } };
    case "collection":
      return { kind: "filters", filters: { ...NO_FILTERS, collection: b.target as CollectionKey } };
    default:
      return { kind: "search", q: b.target };
  }
}

// ---------- Recent searches (kept on this device only) ----------

export const MAX_RECENT = 8;

/** Newest first, no repeats (case-insensitive), at most MAX_RECENT. */
export function addRecent(list: string[], q: string): string[] {
  const clean = q.trim().replace(/\s+/g, " ");
  if (clean.length < 2) return list;
  return [clean, ...list.filter((x) => x.toLowerCase() !== clean.toLowerCase())].slice(0, MAX_RECENT);
}

/** What was stored, checked: anything unexpected is dropped. */
export function parseRecent(raw: string | null): string[] {
  try {
    const v: unknown = raw ? JSON.parse(raw) : [];
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string").slice(0, MAX_RECENT) : [];
  } catch {
    return [];
  }
}

/** Known cuisines are translated; others show as they are, capitalised. */
export function cuisineLabel(t: (k: MessageKey) => string, c: string): string {
  const key = `cuisine.${c.replace(/\s+/g, "_")}` as MessageKey;
  const v = t(key);
  return v === key ? c.charAt(0).toUpperCase() + c.slice(1) : v;
}
