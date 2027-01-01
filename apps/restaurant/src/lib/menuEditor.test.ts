import type { MenuItem } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { emptyDish, fromItem, localProblems, move, toInput, toPaise } from "./menuEditor";

const item: MenuItem = {
  id: "b", name: "Biryani", description: "Kolkata style", price_paise: 22000, is_veg: false, is_available: true, image_url: "",
  contains_egg: true, spice_level: 2, allergens: ["dairy"], calories: 640, protein_g: 31, diet_tags: ["high_protein", "low_oil"], serves: { from: "12:00", until: "16:00" }, served_now: true,
  variants: [{ id: "h", name: "Half", price_paise: 22000 }, { id: "f", name: "Full", price_paise: 38050 }],
  addon_groups: [{ id: "g", name: "Extras", min: 0, max: 2, addons: [{ id: "e", name: "Egg", price_paise: 2000, is_veg: false, is_available: true }] }],
};

describe("menu editor form", () => {
  it("parses rupees", () => {
    expect(toPaise("249")).toBe(24900);
    expect(toPaise("₹ 1,249.50")).toBe(124950);
    expect(toPaise("12.345")).toBeNaN();
    expect(toPaise("abc")).toBeNaN();
  });
  it("round-trips a dish and keeps ids", () => {
    const f = fromItem(item, "c1");
    expect(f.sizes[1]).toEqual({ id: "f", name: "Full", price: "380.50" });
    const input = toInput(f);
    expect(input.variants?.[1]).toEqual({ id: "f", name: "Full", price_paise: 38050 });
    expect(input.addon_groups?.[0]).toMatchObject({ id: "g", min: 0, max: 1 }); // max capped to the 1 add-on
    expect(input.serves).toEqual({ from: "12:00", until: "16:00" });
    expect(input.allergens).toEqual(["dairy"]);
    expect([input.calories, input.protein_g, input.diet_tags]).toEqual([640, 31, ["low_oil"]]); // the server adds high_protein
  });
  it("flags what the owner must fix before saving", () => {
    const f = emptyDish("c1");
    expect(localProblems(f)).toEqual({ name: "length", price_paise: "range" });
    f.name = "Luchi";
    f.sizes = [{ name: "Half", price: "40" }];
    expect(localProblems(f)).toEqual({ variants: "need_two" });
    f.sizes.push({ name: "", price: "60" });
    expect(localProblems(f)["variants.1"]).toBe("length");
    f.groups = [{ name: "Extras", required: false, max: "1", addons: [] }];
    expect(localProblems(f)["addon_groups.0"]).toBe("addon_count");
  });
  it("moves entries", () => {
    expect(move([1, 2, 3], 0, 1)).toEqual([2, 1, 3]);
    expect(move([1, 2, 3], 0, -1)).toEqual([1, 2, 3]);
  });
});
