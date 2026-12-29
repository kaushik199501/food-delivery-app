import { parseDiets } from "@fd/customer-core/diet";
import type { Metadata } from "next";

import { Search } from "@/components/Search";
import { getT } from "@/lib/server";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getT();
  return { title: t("home.search"), robots: { index: false } }; // result pages don't belong in search engines
}

export default async function Page({ searchParams }: { searchParams: Promise<{ q?: string | string[]; diet?: string | string[] }> }) {
  const { q, diet } = await searchParams;
  return <Search initial={(typeof q === "string" ? q : "").slice(0, 60)} initialDiets={parseDiets(typeof diet === "string" ? diet : "")} />;
}
