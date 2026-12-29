import type { MenuItem } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { groupRule, initialPicks, missingGroups, needsSheet, type Picks, summarise, toggleAddon } from "./customise";

const item: MenuItem = {
  id: "b", name: "Biryani", description: "", price_paise: 22000, is_veg: true, is_available: true, image_url: "",
  contains_egg: false, spice_level: 2, allergens: [], calories: null, protein_g: null, diet_tags: [], serves: null, served_now: true,
  variants: [{ id: "half", name: "Half", price_paise: 22000 }, { id: "full", name: "Full", price_paise: 38000 }],
  addon_groups: [
    { id: "base", name: "Rice", min: 1, max: 1, addons: [
      { id: "basmati", name: "Basmati", price_paise: 0, is_veg: true, is_available: true },
      { id: "gobindo", name: "Gobindobhog", price_paise: 3000, is_veg: true, is_available: true }] },
    { id: "x", name: "Extras", min: 0, max: 2, addons: [
      { id: "egg", name: "Egg", price_paise: 2000, is_veg: false, is_available: true },
      { id: "raita", name: "Raita", price_paise: 3000, is_veg: true, is_available: true },
      { id: "salad", name: "Salad", price_paise: 1000, is_veg: true, is_available: true }] },
  ],
};

describe("customise", () => {
  it("needs a pick in required groups", () => {
    let p = initialPicks(item);
    expect(needsSheet(item)).toBe(true);
    expect(missingGroups(item, p)).toEqual(["base"]);
    p = toggleAddon(item, p, "base", "basmati");
    p = toggleAddon(item, p, "base", "gobindo"); // radio: replaces
    expect(p.addons.base).toEqual(["gobindo"]);
    p = toggleAddon(item, p, "base", "gobindo"); // required radio can't be cleared
    expect(missingGroups(item, p)).toEqual([]);
  });
  it("caps checkboxes at max and prices the line", () => {
    let p: Picks = { ...initialPicks(item), variantId: "full" };
    p = toggleAddon(item, p, "base", "basmati");
    for (const a of ["egg", "raita", "salad"]) p = toggleAddon(item, p, "x", a);
    expect(p.addons.x).toEqual(["egg", "raita"]);
    const s = summarise(item, p);
    expect(s).toEqual({ pricePaise: 38000 + 2000 + 3000, options: "Full · Basmati · Egg · Raita", addonIds: ["basmati", "egg", "raita"], isVeg: false });
  });
  it("describes group rules", () => {
    expect(groupRule(1, 1).key).toBe("pick.exactly");
    expect(groupRule(0, 1).key).toBe("pick.optional");
    expect(groupRule(0, 3)).toEqual({ key: "pick.upTo", n: 3, m: 3 });
    expect(groupRule(2, 4)).toEqual({ key: "pick.range", n: 2, m: 4 });
  });
});
