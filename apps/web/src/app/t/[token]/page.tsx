import type { Metadata } from "next";

import { Follow } from "@/components/Follow";
import { getT } from "@/lib/server";

// The address is the secret: keep it out of search engines and referrers.
export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("web.orderTitle"), robots: { index: false, follow: false }, referrer: "no-referrer" };
}

export default async function Page({ params }: { params: Promise<{ token: string }> }) {
  return <Follow token={(await params).token} />;
}
