import { useQuery } from "@tanstack/react-query";

import { api } from "./session";

/** Whether and how a restaurant takes party orders. Rarely changes. */
export function usePartyTerms(restaurantId: string) {
  return useQuery({
    queryKey: ["party-terms", restaurantId],
    enabled: !!restaurantId,
    staleTime: 5 * 60_000,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/parties/restaurants/{restaurantID}", { params: { path: { restaurantID: restaurantId } } });
      if (!data) throw new Error("party terms");
      return data;
    },
  });
}
