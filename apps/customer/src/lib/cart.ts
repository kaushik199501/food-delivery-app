import { type CartRestaurant, cartRules, type CartState, type NewLine } from "@fd/customer-core/cart";
import { create } from "zustand";

type CartStore = CartState & {
  add: (r: CartRestaurant, line: NewLine) => void;
  increment: (key: string) => void;
  remove: (key: string) => void;
  clear: () => void;
};

export const useCart = create<CartStore>((set) => ({
  restaurant: null,
  items: [],
  add: (r, line) => set((s) => cartRules.add(s, r, line)),
  increment: (key) => set((s) => cartRules.increment(s, key)),
  remove: (key) => set((s) => cartRules.remove(s, key)),
  clear: () => set({ restaurant: null, items: [] }),
}));
