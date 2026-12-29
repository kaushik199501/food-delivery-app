import type { Metadata } from "next";

import { Favourites } from "@/components/Favourites";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("fav.title"), robots: { index: false } };
}

export default function Page() {
  return <Favourites />;
}
