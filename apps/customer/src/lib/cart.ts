import { create } from "zustand";

export type CartItem = { itemId: string; name: string; pricePaise: number; isVeg: boolean; quantity: number };
export type CartRestaurant = { id: string; name: string };

export type CartState = {
  restaurant: CartRestaurant | null;
  items: CartItem[];
};

export const MAX_QTY = 20;

/** Pure cart rules, kept apart from the store so they can be unit-tested. */
export const cartRules = {
  /** One restaurant per cart: adding from another restaurant needs the user's OK first. */
  needsReplace(state: CartState, restaurantId: string): boolean {
    return state.restaurant !== null && state.restaurant.id !== restaurantId && state.items.length > 0;
  },
  add(state: CartState, r: CartRestaurant, item: Omit<CartItem, "quantity">): CartState {
    const base = cartRules.needsReplace(state, r.id) ? { restaurant: r, items: [] } : { ...state, restaurant: r };
    const existing = base.items.find((i) => i.itemId === item.itemId);
    if (existing) {
      return {
        ...base,
        items: base.items.map((i) => (i.itemId === item.itemId ? { ...i, quantity: Math.min(MAX_QTY, i.quantity + 1) } : i)),
      };
    }
    return { ...base, items: [...base.items, { ...item, quantity: 1 }] };
  },
  remove(state: CartState, itemId: string): CartState {
    const items = state.items
      .map((i) => (i.itemId === itemId ? { ...i, quantity: i.quantity - 1 } : i))
      .filter((i) => i.quantity > 0);
    return { restaurant: items.length ? state.restaurant : null, items };
  },
  count: (s: CartState) => s.items.reduce((n, i) => n + i.quantity, 0),
  subtotalPaise: (s: CartState) => s.items.reduce((n, i) => n + i.pricePaise * i.quantity, 0),
  quantityOf: (s: CartState, itemId: string) => s.items.find((i) => i.itemId === itemId)?.quantity ?? 0,
};

type CartStore = CartState & {
  add: (r: CartRestaurant, item: Omit<CartItem, "quantity">) => void;
  remove: (itemId: string) => void;
  clear: () => void;
};

export const useCart = create<CartStore>((set) => ({
  restaurant: null,
  items: [],
  add: (r, item) => set((s) => cartRules.add(s, r, item)),
  remove: (itemId) => set((s) => cartRules.remove(s, itemId)),
  clear: () => set({ restaurant: null, items: [] }),
}));
