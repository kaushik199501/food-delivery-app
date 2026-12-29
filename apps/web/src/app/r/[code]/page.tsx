import type { Metadata } from "next";

import { InviteLanding } from "@/components/Invite";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("invite.title"), robots: { index: false, follow: false } };
}

export default async function Page({ params }: { params: Promise<{ code: string }> }) {
  return <InviteLanding code={(await params).code} />;
}
