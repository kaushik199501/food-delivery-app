import type { Metadata } from "next";

import { Addresses } from "@/components/Addresses";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("address.title"), robots: { index: false } };
}

export default function Page() {
  return <Addresses />;
}
