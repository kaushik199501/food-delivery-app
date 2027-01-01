"use client";

import type { Address, AddressInput } from "@fd/api-client";
import { labelOf, pickAddress, removeAddress } from "@fd/customer-core/addresses";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";

import { SPOT_COOKIE, writeCookie } from "./cookies";
import { useI18n } from "./i18n";
import { mine, useSession } from "./session";
import { DEFAULT_SPOT, type Spot } from "./spot";

const KEY = ["addresses"] as const;

/** An API error with its body, so screens can show the right message. */
export type ApiFailure = Error & { body?: { error?: { code?: string } } };
export function fail(body: unknown): never {
  throw Object.assign(new Error("request failed"), { body });
}

export function useAddresses() {
  const { api, signedIn } = useSession();
  return useQuery({
    queryKey: KEY,
    meta: mine,
    enabled: signedIn,
    staleTime: 5 * 60_000, // changes only when the customer edits them
    queryFn: async (): Promise<Address[]> => {
      const { data, error } = await api.identity.GET("/v1/me/addresses");
      if (error) fail(error);
      return data.addresses;
    },
  });
}

export type Place = { lat: number; lng: number; label: string; address?: Address; chosen: boolean };

interface PlaceValue {
  place: Place;
  choose: (s: Spot) => void;
  chooseAddress: (a: Address) => void;
  picking: boolean;
  setPicking: (open: boolean) => void;
}
const Ctx = createContext<PlaceValue | null>(null);

/**
 * Where this order goes. What the visitor picked last (cookie) wins; someone
 * signed in who hasn't picked yet gets their default address.
 */
export function PlaceProvider({ initial, children }: { initial: Spot | null; children: ReactNode }) {
  const { t } = useI18n();
  const [spot, setSpot] = useState(initial);
  const [picking, setPicking] = useState(false);
  const addresses = useAddresses().data;

  const choose = useCallback((s: Spot) => {
    const r = { ...s, lat: Number(s.lat.toFixed(6)), lng: Number(s.lng.toFixed(6)) };
    setSpot(r);
    writeCookie(SPOT_COOKIE, JSON.stringify(r));
  }, []);
  const chooseAddress = useCallback((a: Address) => choose({ lat: a.lat, lng: a.lng, label: labelOf(t, a), addressId: a.id }), [choose, t]);

  const place = useMemo<Place>(() => {
    const saved = spot && !spot.addressId ? undefined : pickAddress(addresses, spot?.addressId ?? null);
    if (saved) return { lat: saved.lat, lng: saved.lng, label: labelOf(t, saved), address: saved, chosen: true };
    return { ...(spot ?? DEFAULT_SPOT), chosen: spot !== null };
  }, [spot, addresses, t]);

  const value = useMemo(() => ({ place, choose, chooseAddress, picking, setPicking }), [place, choose, chooseAddress, picking]);
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function usePlace(): PlaceValue {
  const v = useContext(Ctx);
  if (!v) throw new Error("usePlace outside PlaceProvider");
  return v;
}

export function useSaveAddress() {
  const { api } = useSession();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, input }: { id?: string; input: AddressInput }): Promise<Address> => {
      const res = id
        ? await api.identity.PUT("/v1/me/addresses/{id}", { params: { path: { id } }, body: input })
        : await api.identity.POST("/v1/me/addresses", { body: input });
      if (res.error) fail(res.error);
      return res.data;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  });
}

/** Optimistic: the list changes at once and goes back if the server says no. */
export function useEditAddresses() {
  const { api } = useSession();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ kind, id }: { kind: "delete" | "default"; id: string }) => {
      const params = { params: { path: { id } } };
      const { error } =
        kind === "delete" ? await api.identity.DELETE("/v1/me/addresses/{id}", params) : await api.identity.PUT("/v1/me/addresses/{id}/default", params);
      if (error) fail(error);
    },
    onMutate: async ({ kind, id }) => {
      await qc.cancelQueries({ queryKey: KEY });
      const before = qc.getQueryData<Address[]>(KEY);
      qc.setQueryData<Address[]>(KEY, (list = []) => (kind === "delete" ? removeAddress(list, id) : list.map((a) => ({ ...a, is_default: a.id === id }))));
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(KEY, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
  });
}
