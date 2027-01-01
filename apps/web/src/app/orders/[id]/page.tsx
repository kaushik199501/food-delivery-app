import type { Metadata } from "next";

import { OrderView } from "@/components/OrderView";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("web.orderTitle"), robots: { index: false } };
}

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  return <OrderView id={(await params).id} />;
}
