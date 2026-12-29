import type { Metadata } from "next";

import { Notifications } from "@/components/Notifications";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("notify.title"), robots: { index: false } };
}

export default function Page() {
  return <Notifications />;
}
