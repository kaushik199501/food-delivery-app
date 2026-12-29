import type { OfferBadges } from "@fd/api-client";
import { useQuery } from "@tanstack/react-query";

import { api } from "./session";

/** Live offers for restaurant cards; refreshed at most once a minute. */
export function useOfferBadges() {
  return useQuery({
    queryKey: ["offer-badges"],
    queryFn: async (): Promise<OfferBadges> => {
      const { data, error } = await api.orders.GET("/v1/offers");
      if (error) throw new Error("offers");
      return data;
    },
    staleTime: 60_000,
    retry: 1,
  });
}
