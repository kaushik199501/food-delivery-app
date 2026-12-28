import { create } from "zustand";

/**
 * One cart line: a dish with its chosen size and add-ons. The same dish with
 * different choices is a separate line (key), like on the bill.
 */
export type CartItem = {
  key: string;
  itemId: string;
  name: string;
  /** Size and add-ons as text, e.g. "Full · Raita"; "" for a plain dish. */
  options: string;
  variantId?: string;
  addonIds: string[];
  /** Price of one, with its size and add-ons. */
  pricePaise: number;
  isVeg: boolean;
  quantity: number;
};
export type CartRestaurant = { id: string; name: string };
export type NewLine = Omit<CartItem, "quantity" | "key" | "options" | "addonIds"> & { options?: string; addonIds?: string[] };

export type CartState = {
  restaurant: CartRestaurant | null;
  items: CartItem[];
};

export const MAX_QTY = 20;

export function lineKey(itemId: string, variantId: string | undefined, addonIds: string[]): string {
  return [itemId, variantId ?? "", ...[...addonIds].sort()].join("|");
}

/** Pure cart rules, kept apart from the store so they can be unit-tested. */
export const cartRules = {
  /** One restaurant per cart: adding from another restaurant needs the user's OK first. */
  needsReplace(state: CartState, restaurantId: string): boolean {
    return state.restaurant !== null && state.restaurant.id !== restaurantId && state.items.length > 0;
  },
  add(state: CartState, r: CartRestaurant, line: NewLine): CartState {
    const base = cartRules.needsReplace(state, r.id) ? { restaurant: r, items: [] } : { ...state, restaurant: r };
    const addonIds = line.addonIds ?? [];
    const key = lineKey(line.itemId, line.variantId, addonIds);
    if (base.items.some((i) => i.key === key)) {
      return { ...base, items: base.items.map((i) => (i.key === key ? { ...i, quantity: Math.min(MAX_QTY, i.quantity + 1) } : i)) };
    }
    return { ...base, items: [...base.items, { ...line, options: line.options ?? "", addonIds, key, quantity: 1 }] };
  },
  /** One more of an existing line. */
  increment(state: CartState, key: string): CartState {
    return { ...state, items: state.items.map((i) => (i.key === key ? { ...i, quantity: Math.min(MAX_QTY, i.quantity + 1) } : i)) };
  },
  remove(state: CartState, key: string): CartState {
    const items = state.items.map((i) => (i.key === key ? { ...i, quantity: i.quantity - 1 } : i)).filter((i) => i.quantity > 0);
    return { restaurant: items.length ? state.restaurant : null, items };
  },
  count: (s: CartState) => s.items.reduce((n, i) => n + i.quantity, 0),
  subtotalPaise: (s: CartState) => s.items.reduce((n, i) => n + i.pricePaise * i.quantity, 0),
  /** How many of a dish, across all its choices. */
  quantityOf: (s: CartState, itemId: string) => s.items.filter((i) => i.itemId === itemId).reduce((n, i) => n + i.quantity, 0),
  linesOf: (s: CartState, itemId: string) => s.items.filter((i) => i.itemId === itemId),
  /** What the order service expects. */
  toLines: (s: CartState) =>
    s.items.map((i) => ({
      item_id: i.itemId,
      quantity: i.quantity,
      ...(i.variantId ? { variant_id: i.variantId } : {}),
      ...(i.addonIds.length ? { addon_ids: i.addonIds } : {}),
    })),
};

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
