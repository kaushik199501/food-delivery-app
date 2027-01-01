import type { Metadata } from "next";

import { Login } from "@/components/Login";
import { getT } from "@/lib/server";
import { safeNext } from "@/lib/urls";

export async function generateMetadata(): Promise<Metadata> {
  return { title: (await getT())("web.login"), robots: { index: false } };
}

export default async function Page({ searchParams }: { searchParams: Promise<{ next?: string | string[] }> }) {
  const { next } = await searchParams;
  return <Login next={safeNext(typeof next === "string" ? next : null)} />;
}
