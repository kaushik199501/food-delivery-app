import { describe, expect, it } from "vitest";

import { restaurantPath, safeNext, scriptJson } from "./urls";

describe("safeNext", () => {
  it("keeps pages of this site", () => {
    expect(safeNext("/cart")).toBe("/cart");
    expect(safeNext("/orders/1?paid=1")).toBe("/orders/1?paid=1");
  });
  it("refuses anything that leads elsewhere", () => {
    for (const n of [null, "", "https://evil.test", "//evil.test", "/\\evil.test", "javascript:alert(1)", "/\n/evil.test", "/login?next=/login"]) expect(safeNext(n)).toBe("/");
  });
});

it("builds restaurant links with and without a name or dish", () => {
  expect(restaurantPath({ id: "a", slug: "b-c" })).toBe("/restaurant/a/b-c");
  expect(restaurantPath({ id: "a" }, "d1")).toBe("/restaurant/a?dish=d1");
});

it("never lets page data close its script tag", () => {
  expect(scriptJson({ name: "</script><b>" })).not.toContain("<");
});
