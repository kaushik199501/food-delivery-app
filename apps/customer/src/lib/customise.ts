import type { MenuItem } from "@fd/api-client";

/** What the customer has picked in the customise sheet. */
export type Picks = { variantId?: string; addons: Record<string, string[]> };

export const needsSheet = (item: MenuItem) => item.variants.length > 0 || item.addon_groups.length > 0;

/** Start with the cheapest size picked and nothing else. */
export function initialPicks(item: MenuItem): Picks {
  return { variantId: item.variants[0]?.id, addons: Object.fromEntries(item.addon_groups.map((g) => [g.id, []])) };
}

/** Tap an add-on: radio when the group allows one, checkbox otherwise (up to max). */
export function toggleAddon(item: MenuItem, picks: Picks, groupId: string, addonId: string): Picks {
  const g = item.addon_groups.find((x) => x.id === groupId);
  if (!g) return picks;
  const cur = picks.addons[groupId] ?? [];
  let next: string[];
  if (cur.includes(addonId)) next = g.min === 1 && g.max === 1 ? cur : cur.filter((x) => x !== addonId);
  else if (g.max === 1) next = [addonId];
  else if (cur.length >= g.max) return picks;
  else next = [...cur, addonId];
  return { ...picks, addons: { ...picks.addons, [groupId]: next } };
}

/** Groups still short of their minimum; the Add button waits for these. */
export function missingGroups(item: MenuItem, picks: Picks): string[] {
  return item.addon_groups.filter((g) => (picks.addons[g.id]?.length ?? 0) < g.min).map((g) => g.id);
}

export type Summary = { pricePaise: number; options: string; addonIds: string[]; isVeg: boolean };

/** Price of one, the choices as text (same style as the bill) and the add-on ids. */
export function summarise(item: MenuItem, picks: Picks): Summary {
  const v = item.variants.find((x) => x.id === picks.variantId);
  let price = v ? v.price_paise : item.price_paise;
  let isVeg = item.is_veg;
  const parts: string[] = v ? [v.name] : [];
  const addonIds: string[] = [];
  for (const g of item.addon_groups) {
    for (const a of g.addons) {
      if (picks.addons[g.id]?.includes(a.id)) {
        price += a.price_paise;
        parts.push(a.name);
        addonIds.push(a.id);
        if (!a.is_veg) isVeg = false;
      }
    }
  }
  return { pricePaise: price, options: parts.join(" · "), addonIds, isVeg };
}

/** "Choose 1", "Choose up to 3", "Choose 2 to 4", "Optional · up to 2". */
export function groupRule(min: number, max: number): { key: "pick.exactly" | "pick.upTo" | "pick.range" | "pick.optional"; n: number; m: number } {
  if (min === 0) return { key: max === 1 ? "pick.optional" : "pick.upTo", n: max, m: max };
  if (min === max) return { key: "pick.exactly", n: min, m: max };
  return { key: "pick.range", n: min, m: max };
}
