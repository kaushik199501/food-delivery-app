import type { Metadata } from "next";

import { Invite } from "@/components/Invite";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("invite.title"), robots: { index: false } };
}

export default function Page() {
  return <Invite />;
}
