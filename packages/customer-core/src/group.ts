import type { Group } from "@fd/api-client";

import { type CartState, cartRules, lineKey } from "./cart";

// Group orders: your part of the shared cart is your ordinary cart, marked
// with the group's code and saved to the server as you change it.

/** The code in a pasted link, or a code typed on its own. */
export function groupCode(text: string): string | null {
  const s = text.trim();
  return s.match(/\/g\/([A-Za-z0-9]{10})(?![A-Za-z0-9])/)?.[1] ?? (/^[A-Za-z0-9]{10}$/.test(s) ? s : null);
}

/** Dishes can still be ordered in it. */
export const isLiveGroup = (g: Pick<Group, "status">) => g.status === "open" || g.status === "locked";

/** What the others call you: your first name. */
export const firstName = (fullName: string | undefined) => (fullName ?? "").trim().split(/\s+/)[0]!.slice(0, 40);

/** Your dishes in the group, as a cart. */
export function groupCart(g: Group): CartState {
  const mine = g.people.find((p) => p.is_me)?.lines ?? [];
  return {
    group: g.code,
    restaurant: { id: g.restaurant_id, name: g.restaurant_name },
    items: mine.map((l) => ({
      key: lineKey(l.item_id, l.variant_id ?? undefined, l.addon_ids),
      itemId: l.item_id,
      name: l.name,
      options: l.options,
      ...(l.variant_id ? { variantId: l.variant_id } : {}),
      addonIds: l.addon_ids,
      pricePaise: l.unit_price_paise,
      isVeg: l.is_veg,
      quantity: l.quantity,
    })),
  };
}

const EMPTY: CartState = { restaurant: null, items: [], group: undefined };
const linesOf = (s: CartState) => JSON.stringify(cartRules.toLines(s));

export type GroupSyncDeps = {
  cart: () => CartState;
  setCart: (s: CartState) => void;
  /** Saves your dishes; answers with the group, or the error the server gave. */
  save: (code: string, lines: ReturnType<typeof cartRules.toLines>) => Promise<{ group: Group } | { error: unknown }>;
  /** The group as the server has it now. */
  load: (code: string) => Promise<Group | null>;
  onGroup: (g: Group) => void;
  onProblem: (error: unknown) => void;
  waitMs?: number;
};

/**
 * Keeps your cart and your part of the group the same. A change shows at once
 * and is saved after a short pause; if the server refuses, the cart goes back
 * to what the server has.
 */
export function groupSync(d: GroupSyncDeps) {
  // What the server has for us, as far as we know.
  let known: { code: string; lines: string } | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let saving = false;

  const pending = (s: CartState) => !!known && s.group === known.code && linesOf(s) !== known.lines;

  /** The server's group arrived: by a read, a push or a save. */
  function received(g: Group) {
    const s = d.cart();
    if (s.group !== g.code) return;
    if (!g.joined || !isLiveGroup(g)) {
      known = null;
      d.setCart(EMPTY);
      return;
    }
    if (saving || pending(s)) return; // our own change is on its way
    const theirs = groupCart(g);
    known = { code: g.code, lines: linesOf(theirs) };
    if (linesOf(s) !== known.lines) d.setCart(theirs);
  }

  function changed() {
    if (!pending(d.cart())) return;
    clearTimeout(timer);
    timer = setTimeout(() => void flush(), d.waitMs ?? 400);
  }

  async function flush(): Promise<void> {
    if (saving || !pending(d.cart())) return;
    const s = d.cart();
    const code = s.group!;
    const lines = linesOf(s);
    saving = true;
    const r = await d.save(code, cartRules.toLines(s)).catch((error: unknown) => ({ error }));
    if ("group" in r) {
      known = { code, lines };
      saving = false;
      d.onGroup(r.group);
      return pending(d.cart()) ? flush() : undefined;
    }
    d.onProblem(r.error);
    const now = await d.load(code).catch(() => null);
    saving = false;
    if (!now) return; // offline: the next change tries again
    known = { code, lines: linesOf(d.cart()) }; // give our change up
    d.onGroup(now);
    received(now);
  }

  return { received, changed, flush };
}
