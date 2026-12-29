"use client";

import { type CartRestaurant, cartRules, type CartState, type NewLine } from "@fd/customer-core/cart";
import { useSyncExternalStore } from "react";
import { create } from "zustand";
import { persist } from "zustand/middleware";

type CartStore = CartState & {
  add: (r: CartRestaurant, line: NewLine) => void;
  increment: (key: string) => void;
  remove: (key: string) => void;
  replace: (s: CartState) => void;
  clear: () => void;
};

/** The cart survives a reload and logging in; prices are always checked again by the server. */
export const useCart = create<CartStore>()(
  persist(
    (set) => ({
      restaurant: null,
      items: [],
      add: (r, line) => set((s) => cartRules.add(s, r, line)),
      increment: (key) => set((s) => cartRules.increment(s, key)),
      remove: (key) => set((s) => cartRules.remove(s, key)),
      replace: (s) => set({ group: undefined, ...s }),
      clear: () => set({ restaurant: null, items: [], group: undefined }),
    }),
    { name: "fd.cart.v1", version: 1, partialize: ({ restaurant, items, group }) => ({ restaurant, items, group }) },
  ),
);

const noSubscribe = () => () => {};

/** false on the server and during the first client render, when the saved cart isn't known. */
export function useCartReady(): boolean {
  return useSyncExternalStore(
    noSubscribe,
    () => true,
    () => false,
  );
}

/** The cart as it may be shown: empty until the saved one is known, so pages hydrate cleanly. */
export function useCartView(): CartState {
  const restaurant = useCart((s) => s.restaurant);
  const items = useCart((s) => s.items);
  const group = useCart((s) => s.group);
  const ready = useCartReady();
  return ready ? { restaurant, items, group } : EMPTY;
}
const EMPTY: CartState = { restaurant: null, items: [] };
