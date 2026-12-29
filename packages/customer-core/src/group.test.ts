import type { Group } from "@fd/api-client";
import { describe, expect, it, vi } from "vitest";

import { type CartState, cartRules } from "./cart";
import { firstName, groupCart, groupCode, groupSync } from "./group";

const line = (id: string, quantity = 1) => ({ item_id: id, name: id, unit_price_paise: 10000, quantity, is_veg: true, options: "", addon_ids: [] });
const group = (mine: ReturnType<typeof line>[], over: Partial<Group> = {}): Group => ({
  code: "abcDEF2345", url: "https://x/g/abcDEF2345", restaurant_id: "r1", restaurant_name: "Thakurbari", status: "open", host_name: "Asha",
  is_host: false, joined: true, items_total_paise: 0, expires_at: "",
  people: [
    { id: "h", name: "Asha", is_host: true, is_me: false, done: false, lines: [line("biryani")], items_paise: 10000 },
    { id: "me", name: "Rahul", is_host: false, is_me: true, done: false, lines: mine, items_paise: 0 },
  ],
  ...over,
});

describe("groupCode", () => {
  it("reads links and codes", () => {
    expect(groupCode("Join here: https://food.example/g/abcDEF2345?x=1")).toBe("abcDEF2345");
    expect(groupCode(" abcDEF2345 ")).toBe("abcDEF2345");
    expect(groupCode("https://food.example/t/abcDEF2345")).toBeNull();
    expect(groupCode("abcDEF23456")).toBeNull();
  });
  it("uses the first name", () => expect(firstName("  Asha Rani Sen")).toBe("Asha"));
});

describe("a cart in a group", () => {
  it("stays in the group when the last dish goes, and asks before switching restaurant", () => {
    const s = cartRules.remove(groupCart(group([line("fish")])), "fish|");
    expect(s).toMatchObject({ group: "abcDEF2345", restaurant: { id: "r1" }, items: [] });
    expect(cartRules.needsReplace(s, "r2")).toBe(true);
    expect(cartRules.add(s, { id: "r2", name: "Other" }, { itemId: "x", name: "x", pricePaise: 1, isVeg: true }).group).toBeUndefined();
  });
});

describe("groupSync", () => {
  function make(save: (n: number) => { group: Group } | { error: unknown }, now: Group) {
    let cart: CartState = groupCart(group([]));
    const sent: number[] = [];
    const onProblem = vi.fn();
    const sync = groupSync({
      cart: () => cart, setCart: (s) => (cart = s), onGroup: () => undefined, onProblem,
      load: async () => now,
      save: async (_c, lines) => {
        sent.push(lines.length);
        return save(sent.length);
      },
    });
    const add = (id: string) => (cart = cartRules.add(cart, { id: "r1", name: "Thakurbari" }, { itemId: id, name: id, pricePaise: 1, isVeg: true }));
    return { sync, add, sent, onProblem, cart: () => cart };
  }

  it("doesn't save what the server already has", async () => {
    const m = make(() => ({ group: group([]) }), group([]));
    m.sync.received(group([line("fish")]));
    expect(m.cart().items).toHaveLength(1);
    await m.sync.flush();
    expect(m.sent).toEqual([]);
  });
  it("saves changes and keeps them while an older read arrives", async () => {
    const m = make(() => ({ group: group([line("fish")]) }), group([]));
    m.sync.received(group([]));
    m.add("fish");
    m.sync.received(group([])); // read before our change was saved
    expect(m.cart().items).toHaveLength(1);
    await m.sync.flush();
    expect(m.sent).toEqual([1]);
  });
  it("goes back to the server's dishes when refused", async () => {
    const m = make(() => ({ error: { error: { code: "group_locked" } } }), group([line("fish")], { status: "locked" }));
    m.sync.received(group([line("fish")]));
    m.add("chop");
    await m.sync.flush();
    expect(m.onProblem).toHaveBeenCalledOnce();
    expect(m.cart().items.map((i) => i.itemId)).toEqual(["fish"]);
  });
  it("empties the cart when the group is over or you were taken out", () => {
    for (const over of [{ status: "ordered" as const }, { joined: false }]) {
      const m = make(() => ({ group: group([]) }), group([]));
      m.sync.received(group([line("fish")], over));
      expect(m.cart()).toMatchObject({ restaurant: null, items: [], group: undefined });
    }
  });
});
