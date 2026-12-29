"use client";

import { useQuery } from "@tanstack/react-query";

import { useSession } from "./session";

/** Which features are switched on for this visitor (admin → Feature switches). */
export function useFlags() {
  const { api, signedIn } = useSession();
  return useQuery({
    queryKey: ["flags", signedIn],
    staleTime: 5 * 60_000,
    refetchInterval: 5 * 60_000,
    queryFn: async () => (await api.catalog.GET("/v1/flags", { params: { query: {} } })).data?.flags ?? null,
  });
}
