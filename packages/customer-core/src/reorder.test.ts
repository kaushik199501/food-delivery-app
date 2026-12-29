import type { MenuItem, Order, RestaurantPage } from "@fd/api-client";
import { translate } from "@fd/i18n";
import { describe, expect, it } from "vitest";

import { delayTexts, zoneDelayText } from "./delays";
import { reorderLines } from "./reorder";

const plain = (id: string, name: string, price: number, more: Partial<MenuItem> = {}): MenuItem => ({
  id, name, description: "", price_paise: price, is_veg: true, is_available: true, image_url: "",
  contains_egg: false, spice_level: 0, allergens: [], calories: null, protein_g: null, diet_tags: [], serves: null, served_now: true, variants: [], addon_groups: [], ...more,
});
const biryani = plain("b", "Biryani", 22000, {
  is_veg: false,
  variants: [{ id: "half", name: "Half", price_paise: 24000 }, { id: "full", name: "Full", price_paise: 40000 }],
  addon_groups: [{ id: "x", name: "Extras", min: 0, max: 2, addons: [
    { id: "raita", name: "Raita", price_paise: 3000, is_veg: true, is_available: true },
    { id: "egg", name: "Egg", price_paise: 2000, is_veg: false, is_available: false }] }],
});
const page = { menu: [{ id: "c", name: "Mains", serves: null, items: [
  biryani, plain("k", "Kosha", 30000), plain("f", "Fish fry", 18000, { is_available: false }), plain("l", "Luchi", 6000, { served_now: false }),
] }] } as unknown as Pick<RestaurantPage, "menu">;

type Line = Order["items"][number];
const line = (item_id: string, name: string, quantity: number, more: Partial<Line> = {}): Line =>
  ({ item_id, name, quantity, unit_price_paise: 1, is_veg: true, options: "", addon_ids: [], ...more }) as Line;

describe("reorderLines", () => {
  it("rebuilds lines at today's prices and leaves out what's gone", () => {
    const r = reorderLines({ items: [
      line("b", "Biryani", 2, { variant_id: "full", addon_ids: ["raita"] }),
      line("k", "Kosha", 1),
      line("f", "Fish fry", 1),            // out of stock
      line("l", "Luchi", 4),               // not served now
      line("b", "Biryani", 1, { variant_id: "half", addon_ids: ["egg"] }), // add-on gone
      line("z", "Old dish", 1),            // off the menu
      line("k", "Kosha", 2),               // same line twice: merged
    ] }, page);
    expect(r.missing).toEqual(["Fish fry", "Luchi", "Biryani", "Old dish"]);
    expect(r.items.map((i) => [i.name, i.options, i.pricePaise, i.quantity])).toEqual([
      ["Biryani", "Full · Raita", 43000, 2],
      ["Kosha", "", 30000, 3],
    ]);
    expect(r.items[0]!.isVeg).toBe(false);
  });
  it("drops a sized dish ordered without a size", () => {
    expect(reorderLines({ items: [line("b", "Biryani", 1)] }, page).missing).toEqual(["Biryani"]);
  });
});

const t = (k: Parameters<typeof translate>[1], v?: Record<string, string | number>) => translate("en", k, v);

describe("delays", () => {
  it("explains a longer ETA", () => {
    expect(zoneDelayText(t, { delay_minutes: 0 })).toBeNull();
    expect(zoneDelayText(t, { delay_minutes: 15, delay_reason: "rain" })).toBe("It's raining in your area, so deliveries take about 15 min longer.");
    expect(delayTexts(t, { busy_minutes: 10, zone_minutes: 0 })).toEqual(["This kitchen is very busy, so food takes about 10 min longer."]);
    expect(delayTexts(t, undefined)).toEqual([]);
  });
});
