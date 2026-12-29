import type { Metadata } from "next";

import { Checkout } from "@/components/Checkout";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("cart.title"), robots: { index: false } };
}

export default function Page() {
  return <Checkout />;
}
