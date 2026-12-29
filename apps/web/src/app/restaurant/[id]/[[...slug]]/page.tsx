import { cuisineLabel } from "@fd/customer-core/discovery";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { Restaurant } from "@/components/Restaurant";
import { fetchOffers, fetchRestaurant, getT, siteUrl } from "@/lib/server";
import { restaurantPath, scriptJson } from "@/lib/urls";

type Props = { params: Promise<{ id: string }>; searchParams: Promise<{ dish?: string | string[] }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { data } = await fetchRestaurant((await params).id);
  if (!data) return { robots: { index: false } };
  const t = await getT();
  const r = data.restaurant;
  const description = t("web.restaurant.metaDescription", { cuisines: r.cuisines.map((c) => cuisineLabel(t, c)).join(", "), name: r.name, area: r.area });
  return {
    title: t("web.restaurant.metaTitle", { name: r.name, area: r.area }),
    description,
    alternates: { canonical: restaurantPath(r) },
    openGraph: { title: r.name, description, ...(r.image_url ? { images: [r.image_url] } : {}) },
  };
}

const DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

export default async function Page({ params, searchParams }: Props) {
  const { id } = await params;
  const { dish } = await searchParams;
  const [{ data, status }, offers] = await Promise.all([fetchRestaurant(id), fetchOffers()]);
  if (status === 404 || status === 400) notFound();
  if (!data) throw new Error("the restaurant could not be loaded"); // error.tsx offers to try again
  const r = data.restaurant;
  // What search engines read: address, opening hours, rating and the menu.
  const ld = {
    "@context": "https://schema.org",
    "@type": "Restaurant",
    name: r.name,
    url: siteUrl() + restaurantPath(r),
    servesCuisine: r.cuisines,
    address: { "@type": "PostalAddress", streetAddress: r.address, addressLocality: "Kolkata", addressRegion: "West Bengal", addressCountry: "IN" },
    geo: { "@type": "GeoCoordinates", latitude: r.lat, longitude: r.lng },
    ...(r.image_url ? { image: r.image_url } : {}),
    ...(r.rating > 0 && r.rating_count > 0 ? { aggregateRating: { "@type": "AggregateRating", ratingValue: r.rating, ratingCount: r.rating_count } } : {}),
    ...(data.hours.length ? { openingHoursSpecification: data.hours.map((h) => ({ "@type": "OpeningHoursSpecification", dayOfWeek: DAYS[h.day], opens: h.opens, closes: h.closes })) } : {}),
    hasMenu: {
      "@type": "Menu",
      hasMenuSection: data.menu
        .filter((c) => c.items.length)
        .map((c) => ({
          "@type": "MenuSection",
          name: c.name,
          hasMenuItem: c.items.map((i) => ({ "@type": "MenuItem", name: i.name, ...(i.description ? { description: i.description } : {}), offers: { "@type": "Offer", price: (i.price_paise / 100).toFixed(2), priceCurrency: "INR" } })),
        })),
    },
  };
  return (
    <>
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: scriptJson(ld) }} />
      <Restaurant initial={data} offers={offers} dish={typeof dish === "string" ? dish : undefined} />
    </>
  );
}
