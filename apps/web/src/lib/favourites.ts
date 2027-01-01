"use client";

import { listed, NOTHING_SAVED, type Saved, type SavedKind, setListed, setSaved, toggled, withHearts } from "@fd/customer-core/favourites";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { usePlace } from "./place";
import { mine, useSession } from "./session";

const KEY = ["favourites"];

/** Everything the customer saved. One read serves every heart on the page. */
export function useFavourites() {
  const { api, signedIn } = useSession();
  const { place } = usePlace();
  const lat = Number(place.lat.toFixed(3));
  const lng = Number(place.lng.toFixed(3));
  return useQuery({
    queryKey: [...KEY, lat, lng],
    meta: mine,
    enabled: signedIn,
    staleTime: 60_000,
    queryFn: async (): Promise<Saved> => {
      const { data } = await api.catalog.GET("/v1/favourites", { params: { query: { lat, lng } } });
      if (!data) throw new Error("favourites");
      return withHearts(data);
    },
  });
}

/** Changes the screen at once; puts it back if the server says no. */
function useChange<V>(send: (v: V) => Promise<void>, show: (s: Saved, v: V) => Saved) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: send,
    onMutate: async (v: V) => {
      await qc.cancelQueries({ queryKey: KEY });
      const before = qc.getQueriesData<Saved>({ queryKey: KEY });
      qc.setQueriesData<Saved>({ queryKey: KEY }, (s) => show(s ?? NOTHING_SAVED, v));
      return before;
    },
    onError: (_e, _v, before) => before?.forEach(([k, s]) => qc.setQueryData(k, s)),
    onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
  });
}

export function useSetSaved() {
  const { api } = useSession();
  return useChange<{ kind: SavedKind; id: string; on: boolean }>(
    (v) => setSaved(api, v.kind, v.id, v.on),
    (s, v) => toggled(s, v.kind, v.id, v.on),
  );
}

export function useSetListed() {
  const { api } = useSession();
  return useChange<{ list: string; favourite: string; on: boolean }>(
    (v) => setListed(api, v.list, v.favourite, v.on),
    (s, v) => listed(s, v.list, v.favourite, v.on),
  );
}

export function useRefreshFavourites() {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: KEY });
}
