import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { PartyAsk } from "@/components/PartyAsk";
import { fetchRestaurant, getT } from "@/lib/server";

type Props = { params: Promise<{ id: string }> };

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const { data } = await fetchRestaurant((await params).id);
  if (!data) return {};
  return { title: (await getT())("party.askTitle", { name: data.restaurant.name }), robots: { index: false } };
}

export default async function Page({ params }: Props) {
  const { data, status } = await fetchRestaurant((await params).id);
  if (status === 404 || status === 400) notFound();
  if (!data) throw new Error("the restaurant could not be loaded");
  return <PartyAsk page={data} />;
}
