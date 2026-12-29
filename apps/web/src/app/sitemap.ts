import type { MetadataRoute } from "next";

import { fetchRestaurants, siteUrl } from "@/lib/server";
import { AREAS } from "@/lib/spot";
import { restaurantPath } from "@/lib/urls";

export const dynamic = "force-dynamic"; // restaurants come and go; the fetches are cached

/** Every restaurant that delivers to one of the main areas. */
export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const lists = await Promise.all(AREAS.map((a) => fetchRestaurants(a.lat, a.lng)));
  const paths = new Set(lists.flatMap((l) => l?.restaurants ?? []).map((r) => restaurantPath(r)));
  return [{ url: siteUrl() }, ...[...paths].map((p) => ({ url: siteUrl() + p }))];
}
