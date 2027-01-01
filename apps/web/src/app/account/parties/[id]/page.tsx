import type { Metadata } from "next";

import { PartyPage } from "@/components/Parties";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("party.title"), robots: { index: false } };
}

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <PartyPage id={(await params).id} />;
}
