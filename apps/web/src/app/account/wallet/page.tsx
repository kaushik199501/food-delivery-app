import type { Metadata } from "next";

import { Wallet } from "@/components/Wallet";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("wallet.title"), robots: { index: false } };
}

export default function Page() {
  return <Wallet />;
}
