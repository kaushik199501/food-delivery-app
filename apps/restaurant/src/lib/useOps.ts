import { useQuery } from "@tanstack/react-query";

import { useSession } from "./session";

/** The kitchen's missed orders and the time it has to accept (#29). Shared by the header and the board. */
export function useOps(restaurantId: string | undefined) {
  const { api } = useSession();
  return useQuery({
    queryKey: ["ops", restaurantId],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/restaurants/{restaurantID}/ops", {
        params: { path: { restaurantID: restaurantId as string } },
      });
      if (error || !data) throw new Error("ops");
      return data;
    },
    enabled: !!restaurantId,
    staleTime: 60_000,
    refetchInterval: 120_000,
  });
}
