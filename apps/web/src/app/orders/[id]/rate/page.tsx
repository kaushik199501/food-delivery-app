import type { Metadata } from "next";

import { Rate } from "@/components/Rate";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("rate.cta"), robots: { index: false } };
}

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <Rate id={(await params).id} />;
}
