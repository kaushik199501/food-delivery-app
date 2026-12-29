import type { Metadata } from "next";

import { GiftCards } from "@/components/GiftCards";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("giftcard.title"), robots: { index: false } };
}

export default function Page() {
  return <GiftCards />;
}
