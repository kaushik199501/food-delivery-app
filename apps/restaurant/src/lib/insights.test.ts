import type { MenuCategory } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { busiest, funnel, heat, hourSpan, leastSold, share, weakStep } from "./insights";

const week = (cells: [number, number, number][]) => {
  const w = Array.from({ length: 7 }, () => Array<number>(24).fill(0));
  for (const [d, h, n] of cells) w[d]![h] = n;
  return w;
};

describe("insights", () => {
  it("leaves out orders from days without visits", () => {
    const f = funnel(
      [
        { day: "2027-01-05", menu: 60, cart: 20 },
        { day: "2027-01-06", menu: 40, cart: 10 },
      ],
      [
        { day: "2027-01-01", people: 99 },
        { day: "2027-01-06", people: 9 },
      ],
    );
    expect(f).toEqual({ menu: 100, cart: 30, ordered: 9, since: "2027-01-05" });
    expect(funnel([], [{ day: "2027-01-01", people: 3 }])).toEqual({ menu: 0, cart: 0, ordered: 0, since: null });
  });

  it("points at the step losing people, only with enough visits", () => {
    expect(weakStep({ menu: 100, cart: 10, ordered: 9, since: null })).toBe("menu");
    expect(weakStep({ menu: 100, cart: 30, ordered: 9, since: null })).toBe("cart");
    expect(weakStep({ menu: 100, cart: 30, ordered: 20, since: null })).toBeNull();
    expect(weakStep({ menu: 10, cart: 0, ordered: 0, since: null })).toBeNull();
    expect(share(5, 0)).toBe(0);
    expect(share(5, 4)).toBe(100); // reorders skip the menu
  });

  it("shades and trims the week", () => {
    expect([0, 1, 5, 10].map((n) => heat(n, 10))).toEqual([0, 1, 2, 4]);
    const w = week([
      [4, 20, 9],
      [0, 12, 3],
      [6, 13, 9],
    ]);
    expect(hourSpan(w)).toEqual([12, 20]);
    expect(busiest(w, 2)).toEqual([
      { day: 4, hour: 20 },
      { day: 6, hour: 13 },
    ]);
    expect(hourSpan(week([]))).toBeNull();
  });

  it("lists slow dishes that are on sale", () => {
    const item = (name: string, is_available = true) => ({ name, is_available });
    const menu = [{ items: [item("A"), item("B"), item("Off", false), item("C")] }] as unknown as MenuCategory[];
    const sold = [
      { name: "A", quantity: 9, orders: 9, sales_paise: 1 },
      { name: "B", quantity: 2, orders: 2, sales_paise: 1 },
    ];
    expect(leastSold(menu, sold, 2)).toEqual([
      { name: "C", quantity: 0 },
      { name: "B", quantity: 2 },
    ]);
    expect(leastSold(menu, sold, 5)).toEqual([]);
  });
});
