import type { Metadata } from "next";

import { GroupView } from "@/components/GroupView";
import { getT } from "@/lib/server";

// Whoever has the address can join: keep it out of search engines and referrers.
export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("group.title"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default async function Page({ params }: { params: Promise<{ code: string }> }) {
  return <GroupView code={(await params).code} />;
}
