import type { MenuItem, Order, RestaurantPage } from "@fd/api-client";

import { type CartItem, lineKey, MAX_QTY } from "./cart";
import { missingGroups, type Picks, summarise } from "./customise";

/**
 * "Order again": rebuild a past order's lines from today's menu, at today's
 * prices. A dish that is gone, out of stock, not served now, or whose size or
 * add-on is gone is left out and named in `missing`.
 */
export function reorderLines(order: Pick<Order, "items">, page: Pick<RestaurantPage, "menu">): { items: CartItem[]; missing: string[] } {
  const byId = new Map<string, MenuItem>();
  for (const c of page.menu) for (const it of c.items) byId.set(it.id, it);
  const items: CartItem[] = [];
  const missing: string[] = [];
  for (const line of order.items) {
    const it = byId.get(line.item_id);
    const picks = it ? picksFor(it, line.variant_id ?? undefined, line.addon_ids ?? []) : null;
    if (!it || !it.is_available || !it.served_now || !picks || missingGroups(it, picks).length) {
      missing.push(line.name);
      continue;
    }
    const s = summarise(it, picks);
    const key = lineKey(it.id, picks.variantId, s.addonIds);
    const same = items.find((i) => i.key === key);
    if (same) {
      same.quantity = Math.min(MAX_QTY, same.quantity + line.quantity);
      continue;
    }
    items.push({
      key, itemId: it.id, name: it.name, options: s.options, variantId: picks.variantId, addonIds: s.addonIds,
      pricePaise: s.pricePaise, isVeg: s.isVeg, quantity: Math.min(MAX_QTY, line.quantity),
    });
  }
  return { items, missing };
}

/** The same size and add-ons as last time, or null if any of them is gone. */
function picksFor(it: MenuItem, variantId: string | undefined, addonIds: string[]): Picks | null {
  if (variantId ? !it.variants.some((v) => v.id === variantId) : it.variants.length > 0) return null;
  const addons: Record<string, string[]> = Object.fromEntries(it.addon_groups.map((g) => [g.id, []]));
  for (const id of addonIds) {
    const g = it.addon_groups.find((x) => x.addons.some((a) => a.id === id && a.is_available));
    if (!g) return null;
    addons[g.id]!.push(id);
  }
  return { variantId, addons };
}
