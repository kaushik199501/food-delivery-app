import type { Metadata } from "next";

import { Orders } from "@/components/Orders";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("home.yourOrders"), robots: { index: false } };
}

export default function Page() {
  return <Orders />;
}
