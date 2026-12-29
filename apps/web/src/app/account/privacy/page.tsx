import type { Metadata } from "next";

import { Privacy } from "@/components/Privacy";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("privacy.title"), robots: { index: false } };
}

export default function Page() {
  return <Privacy />;
}
