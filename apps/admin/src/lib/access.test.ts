import { describe, expect, it } from "vitest";

import { canOpen, hasAny, homeFor } from "./access";

const r = (...names: string[]) => names.map((name) => ({ name }));

describe("admin access", () => {
  it("shows each role its pages", () => {
    expect(canOpen(r("admin"), "/settings")).toBe(true);
    expect(canOpen(r("staff_support"), "/settings")).toBe(false);
    expect(canOpen(r("staff_support"), "/orders")).toBe(true);
    expect(canOpen(r("staff_marketing"), "/finance")).toBe(false);
    expect(canOpen(r("staff_finance"), "/finance")).toBe(true);
    expect(canOpen(r("staff_ops", "staff_finance"), "/live")).toBe(true);
    expect(canOpen(r("staff_ops"), "/unknown")).toBe(false);
  });
  it("checks actions and finds a landing page", () => {
    expect(hasAny(r("staff_ops"), "staff_support")).toBe(false);
    expect(hasAny(r("admin"), "staff_support")).toBe(true);
    expect(homeFor(r("staff_marketing"), ["/orders", "/live", "/coupons"])).toBe("/coupons");
  });
});
