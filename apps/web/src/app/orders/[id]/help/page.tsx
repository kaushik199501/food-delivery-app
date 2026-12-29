import type { Metadata } from "next";

import { Help } from "@/components/Help";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("help.title"), robots: { index: false } };
}

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <Help id={(await params).id} />;
}
