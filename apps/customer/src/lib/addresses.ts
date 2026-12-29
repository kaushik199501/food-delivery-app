import type { Address, AddressInput } from "@fd/api-client";
import { pickAddress, removeAddress } from "@fd/customer-core/addresses";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";

import { useDeliverySpot } from "./location";
import { api } from "./session";

const KEY = ["addresses"] as const;

export type AddressError = Error & { body?: { error?: { code?: string; message?: string } } };

function fail(e: unknown): never {
  const err = new Error("request failed") as AddressError;
  err.body = e as AddressError["body"];
  throw err;
}

export function useAddresses() {
  return useQuery({
    queryKey: KEY,
    queryFn: async (): Promise<Address[]> => {
      const { data, error } = await api.identity.GET("/v1/me/addresses");
      if (error) fail(error);
      return data.addresses;
    },
    staleTime: 5 * 60_000, // changes only when the customer edits them
  });
}

// ---- Which saved address this order goes to (until the app restarts) ----

let chosenId: string | null = null;
const listeners = new Set<() => void>();
export function chooseAddress(id: string | null) {
  chosenId = id;
  listeners.forEach((l) => l());
}
function useChosenId() {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => chosenId,
  );
}

export type DeliveryPlace =
  | { kind: "saved"; address: Address; lat: number; lng: number; label: string }
  | { kind: "here"; lat: number; lng: number; label: string; fromDevice: boolean };

/** Where to deliver: a saved address when there is one, else the phone's location. */
export function useDeliveryPlace(): { place: DeliveryPlace; loading: boolean } {
  const addresses = useAddresses();
  const chosen = useChosenId();
  const { spot, loading } = useDeliverySpot();
  const a = pickAddress(addresses.data, chosen);
  if (a) return { place: { kind: "saved", address: a, lat: a.lat, lng: a.lng, label: a.text }, loading: false };
  return { place: { kind: "here", ...spot }, loading: loading || addresses.isLoading };
}

export function useSaveAddress() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, input }: { id?: string; input: AddressInput }): Promise<Address> => {
      const res = id
        ? await api.identity.PUT("/v1/me/addresses/{id}", { params: { path: { id } }, body: input })
        : await api.identity.POST("/v1/me/addresses", { body: input });
      if (res.error) fail(res.error);
      return res.data;
    },
    onSuccess: (a) => {
      chooseAddress(a.id);
      return qc.invalidateQueries({ queryKey: KEY });
    },
  });
}

/** Optimistic: the list changes at once and goes back if the server says no. */
export function useDeleteAddress() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.identity.DELETE("/v1/me/addresses/{id}", { params: { path: { id } } });
      if (error) fail(error);
    },
    onMutate: async (id) => {
      await qc.cancelQueries({ queryKey: KEY });
      const before = qc.getQueryData<Address[]>(KEY);
      qc.setQueryData<Address[]>(KEY, (list) => removeAddress(list ?? [], id));
      if (chosenId === id) chooseAddress(null);
      return { before };
    },
    onError: (_e, _id, ctx) => qc.setQueryData(KEY, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
  });
}

export function useMakeDefault() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.identity.PUT("/v1/me/addresses/{id}/default", { params: { path: { id } } });
      if (error) fail(error);
    },
    onMutate: async (id) => {
      await qc.cancelQueries({ queryKey: KEY });
      const before = qc.getQueryData<Address[]>(KEY);
      qc.setQueryData<Address[]>(KEY, (list) => (list ?? []).map((a) => ({ ...a, is_default: a.id === id })));
      return { before };
    },
    onError: (_e, _id, ctx) => qc.setQueryData(KEY, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
  });
}

export async function checkAddress(input: AddressInput) {
  const { data, error } = await api.identity.POST("/v1/me/addresses/check", { body: input });
  if (error) fail(error);
  return data;
}

export async function reversePlace(lat: number, lng: number): Promise<string | null> {
  try {
    const { data } = await api.identity.GET("/v1/places/reverse", { params: { query: { lat, lng } } });
    return data?.place?.area ?? null;
  } catch {
    return null;
  }
}
