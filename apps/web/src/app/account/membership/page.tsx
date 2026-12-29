import type { Metadata } from "next";

import { Membership } from "@/components/Membership";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("member.title"), robots: { index: false } };
}

export default function Page() {
  return <Membership />;
}
