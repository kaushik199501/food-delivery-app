import type { Metadata } from "next";

import { Chat } from "@/components/Chat";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("chat.supportTitle"), robots: { index: false } };
}

/** /chat/support is our team; /chat/<order id> is that order's rider. */
export default async function Page({ params }: { params: Promise<{ thread: string }> }) {
  const { thread } = await params;
  return <Chat thread={thread === "support" ? "support:me" : `order:${thread}`} />;
}
