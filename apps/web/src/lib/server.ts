import "server-only";

import type { HomeFeed, OfferBadges, RestaurantPage, RestaurantSummary, Reviews, ZoneInfo } from "@fd/api-client";
import { createTranslator, locales, messagesFor, pickLocale, type Locale } from "@fd/i18n";
import { cookies, headers } from "next/headers";
import { cache } from "react";

import { LOCALE_COOKIE, SPOT_COOKIE } from "./cookies";
import { MESSAGE_GROUPS } from "./messages";
import { parseSpot } from "./spot";

// Services as seen from this server (inside Docker they have other names).
const CATALOG = process.env.CATALOG_URL ?? "http://localhost:8081";
const ORDERS = process.env.ORDERS_URL ?? "http://localhost:8083";

/** The site's public address, for canonical links and the sitemap. */
export const siteUrl = () => (process.env.SITE_URL ?? "http://localhost:3002").replace(/\/+$/, "");

export const getLocale = cache(async (): Promise<Locale> => {
  const saved = (await cookies()).get(LOCALE_COOKIE)?.value;
  if ((locales as readonly string[]).includes(saved ?? "")) return saved as Locale;
  const accept = (await headers()).get("accept-language") ?? "";
  return pickLocale(accept.split(",").map((p) => p.split(";")[0]!.trim()));
});

export const getT = cache(async () => createTranslator(await getLocale()));

export const getMessages = (locale: Locale) => messagesFor(locale, MESSAGE_GROUPS);

export async function getSpot() {
  return parseSpot((await cookies()).get(SPOT_COOKIE)?.value);
}

/**
 * Public data for the first render. A slow or failing service must not take
 * the page down: null lets the browser try again and show its own message.
 */
async function read<T>(url: string, revalidate: number | false): Promise<{ data: T | null; status: number }> {
  try {
    const res = await fetch(url, { ...(revalidate === false ? { cache: "no-store" as const } : { next: { revalidate } }), signal: AbortSignal.timeout(4000) });
    return { data: res.ok ? ((await res.json()) as T) : null, status: res.status };
  } catch {
    return { data: null, status: 0 };
  }
}

export type RestaurantList = { restaurants: RestaurantSummary[]; total: number; zone: ZoneInfo };

/** Not cached: it carries paid places (#46), which must be current, counted per view, and good for an hour. */
export const fetchHome = async (lat: number, lng: number) => (await read<HomeFeed>(`${CATALOG}/v1/home?lat=${lat}&lng=${lng}`, false)).data;
export const fetchRestaurants = async (lat: number, lng: number, query = "") =>
  (await read<RestaurantList>(`${CATALOG}/v1/restaurants?lat=${lat}&lng=${lng}${query}`, 30)).data;
export const fetchOffers = async () => (await read<OfferBadges>(`${ORDERS}/v1/offers`, 60)).data;
export const fetchReviews = async (id: string) => (await read<Reviews>(`${ORDERS}/v1/restaurants/${id}/reviews?limit=20&offset=0`, 60)).data;

/** Shared by the page and its metadata, so one visit makes one call. */
export const fetchRestaurant = cache(async (id: string) => {
  if (!/^[0-9a-f-]{36}$/i.test(id)) return { data: null, status: 404 };
  return read<RestaurantPage>(`${CATALOG}/v1/restaurants/${id}`, 30);
});
