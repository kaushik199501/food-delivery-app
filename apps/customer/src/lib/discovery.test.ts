import { describe, expect, it, vi } from "vitest";

vi.mock("expo-secure-store", () => ({}));

import { activeCount, addRecent, bannerAction, filterQuery, MAX_RECENT, NO_FILTERS } from "./discovery";

describe("discovery", () => {
  it("builds list query parameters from chips", () => {
    expect(filterQuery(NO_FILTERS)).toEqual({});
    expect(filterQuery({ ...NO_FILTERS, sort: "rating", rating4: true, fast: true, veg: true, budget: true, cuisine: "bengali" })).toEqual({
      sort: "rating", min_rating: 4, max_eta: 30, veg: "1", max_cost_paise: 30000, cuisine: "bengali",
    });
    expect(activeCount({ ...NO_FILTERS, veg: true, collection: "fast" })).toBe(2);
    // "Offers" is applied on the phone: counted, never sent.
    expect(filterQuery({ ...NO_FILTERS, offers: true })).toEqual({});
    expect(activeCount({ ...NO_FILTERS, offers: true })).toBe(1);
  });
  it("turns banners into actions", () => {
    expect(bannerAction({ target_kind: "restaurant", target: "r1" })).toEqual({ kind: "restaurant", id: "r1" });
    expect(bannerAction({ target_kind: "cuisine", target: "biryani" })).toMatchObject({ kind: "filters", filters: { cuisine: "biryani" } });
    expect(bannerAction({ target_kind: "collection", target: "fast" })).toMatchObject({ kind: "filters", filters: { collection: "fast" } });
    expect(bannerAction({ target_kind: "search", target: "rolls" })).toEqual({ kind: "search", q: "rolls" });
  });
  it("keeps recent searches tidy", () => {
    let l: string[] = [];
    l = addRecent(l, "  Biryani ");
    l = addRecent(l, "rolls");
    l = addRecent(l, "biryani");
    l = addRecent(l, "x");
    expect(l).toEqual(["biryani", "rolls"]);
    for (let i = 0; i < 20; i++) l = addRecent(l, `dish ${i}`);
    expect(l).toHaveLength(MAX_RECENT);
    expect(l[0]).toBe("dish 19");
  });
});
