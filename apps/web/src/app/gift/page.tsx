import type { Metadata } from "next";

import { OpenGift } from "@/components/OpenGift";
import { getT } from "@/lib/server";

// The code comes after the # in the address, which browsers never send to a server.
export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("giftcard.got"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default function Page() {
  return <OpenGift />;
}
