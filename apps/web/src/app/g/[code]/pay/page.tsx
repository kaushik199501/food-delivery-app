import type { Metadata } from "next";

import { GroupCheckout } from "@/components/Checkout";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("group.title"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default async function Page({ params }: { params: Promise<{ code: string }> }) {
  return <GroupCheckout code={(await params).code} />;
}
