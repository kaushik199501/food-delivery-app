"use client";

import type { OfferBadges } from "@fd/api-client";
import { useQuery } from "@tanstack/react-query";

import { useSession } from "./session";

/** Live offers for restaurant cards; refreshed at most once a minute. */
export function useOfferBadges(initial?: OfferBadges | null) {
  const { api } = useSession();
  return useQuery({
    queryKey: ["offer-badges"],
    initialData: initial ?? undefined,
    staleTime: 60_000,
    queryFn: async (): Promise<OfferBadges> => {
      const { data } = await api.orders.GET("/v1/offers");
      if (!data) throw new Error("offers");
      return data;
    },
  });
}
