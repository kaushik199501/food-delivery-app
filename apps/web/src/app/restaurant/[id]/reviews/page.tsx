import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { Reviews } from "@/components/Reviews";
import { fetchRestaurant, fetchReviews, getT } from "@/lib/server";

type Props = { params: Promise<{ id: string }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { id } = await params;
  const { data } = await fetchRestaurant(id);
  if (!data) return {};
  const t = await getT();
  return { title: t("reviews.titleFor", { name: data.restaurant.name }), alternates: { canonical: `/restaurant/${id}/reviews` } };
}

export default async function Page({ params }: Props) {
  const { id } = await params;
  const [{ data, status }, reviews] = await Promise.all([fetchRestaurant(id), fetchReviews(id)]);
  if (status === 404 || status === 400) notFound();
  if (!data) throw new Error("the restaurant could not be loaded");
  return <Reviews restaurant={data.restaurant} initial={reviews} />;
}
