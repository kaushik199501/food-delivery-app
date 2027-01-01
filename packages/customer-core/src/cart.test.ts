import { describe, expect, it } from "vitest";

import { cartRules, type CartState, lineKey, MAX_QTY } from "./cart";

const empty: CartState = { restaurant: null, items: [] };
const r1 = { id: "r1", name: "Nawabi Handi" };
const r2 = { id: "r2", name: "Red Lantern" };
const biryani = { itemId: "b", name: "Biryani", pricePaise: 34000, isVeg: false };
const firni = { itemId: "f", name: "Firni", pricePaise: 9000, isVeg: true };
const fullEgg = { ...biryani, variantId: "full", addonIds: ["egg"], options: "Full · Egg", pricePaise: 42000 };

describe("cart", () => {
  it("adds, counts and totals", () => {
    let s = cartRules.add(empty, r1, biryani);
    s = cartRules.add(s, r1, biryani);
    s = cartRules.add(s, r1, firni);
    expect(cartRules.count(s)).toBe(3);
    expect(cartRules.subtotalPaise(s)).toBe(77000);
    expect(cartRules.quantityOf(s, "b")).toBe(2);
  });
  it("keeps the same dish with other choices on its own line", () => {
    let s = cartRules.add(empty, r1, biryani);
    s = cartRules.add(s, r1, fullEgg);
    s = cartRules.add(s, r1, { ...fullEgg, addonIds: ["egg"] });
    expect(s.items).toHaveLength(2);
    expect(cartRules.quantityOf(s, "b")).toBe(3);
    expect(cartRules.subtotalPaise(s)).toBe(34000 + 2 * 42000);
    expect(cartRules.toLines(s)).toEqual([
      { item_id: "b", quantity: 1 },
      { item_id: "b", quantity: 2, variant_id: "full", addon_ids: ["egg"] },
    ]);
    s = cartRules.remove(s, lineKey("b", "full", ["egg"]));
    s = cartRules.increment(s, lineKey("b", undefined, []));
    expect(s.items.map((i) => i.quantity)).toEqual([2, 1]);
  });
  it("treats add-ons in any order as the same line", () => {
    expect(lineKey("b", "v", ["y", "x"])).toBe(lineKey("b", "v", ["x", "y"]));
  });
  it("keeps one restaurant per cart", () => {
    const s = cartRules.add(empty, r1, biryani);
    expect(cartRules.needsReplace(s, "r1")).toBe(false);
    expect(cartRules.needsReplace(s, "r2")).toBe(true);
    const replaced = cartRules.add(s, r2, firni);
    expect(replaced.restaurant?.id).toBe("r2");
    expect(replaced.items.map((i) => i.itemId)).toEqual(["f"]);
  });
  it("removes down to empty and forgets the restaurant", () => {
    let s = cartRules.add(empty, r1, biryani);
    s = cartRules.remove(s, s.items[0]!.key);
    expect(s).toEqual(empty);
  });
  it("caps quantity", () => {
    let s = empty;
    for (let i = 0; i < MAX_QTY + 5; i++) s = cartRules.add(s, r1, biryani);
    expect(cartRules.quantityOf(s, "b")).toBe(MAX_QTY);
  });
});
