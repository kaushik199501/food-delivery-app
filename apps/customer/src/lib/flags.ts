import { useQuery } from "@tanstack/react-query";

import { api } from "@/lib/session";

/**
 * Feature flags from the server (#31): which features are on for this person.
 * Checked when the app opens and every 5 minutes.
 */
export function useFlags() {
  return useQuery({
    queryKey: ["flags"],
    queryFn: async () => (await api.catalog.GET("/v1/flags", { params: { query: {} } })).data?.flags ?? null,
    staleTime: 5 * 60_000,
    refetchInterval: 5 * 60_000,
  });
}
