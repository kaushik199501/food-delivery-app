"use client";

import type { PartyTerms } from "@fd/api-client";
import { useQuery } from "@tanstack/react-query";

import { fail } from "./place";
import { useSession } from "./session";

/** Whether and how a restaurant takes party orders. Rarely changes. */
export function usePartyTerms(restaurantId: string) {
  const { api } = useSession();
  return useQuery({
    queryKey: ["party-terms", restaurantId],
    staleTime: 5 * 60_000,
    queryFn: async (): Promise<PartyTerms> => {
      const { data, error } = await api.orders.GET("/v1/parties/restaurants/{restaurantID}", { params: { path: { restaurantID: restaurantId } } });
      if (!data) fail(error);
      return data;
    },
  });
}
