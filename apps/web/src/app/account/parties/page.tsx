import type { Metadata } from "next";

import { Parties } from "@/components/Parties";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("party.title"), robots: { index: false } };
}

export default function Page() {
  return <Parties />;
}
