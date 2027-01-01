import { translate } from "@fd/i18n";
import { describe, expect, it, vi } from "vitest";

vi.mock("./session", () => ({ api: {} }));
vi.mock("@tanstack/react-query", () => ({ useQuery: () => ({}) }));

import { badgeFor, feesTax, hasOwnOffer, offerText, problemKey, surgeKey } from "./offers";

const t = (k: Parameters<typeof translate>[1], v?: Record<string, string | number>) => translate("en", k, v);

describe("offerText", () => {
  it("describes each kind", () => {
    expect(offerText(t, "en", { kind: "percent", value: 2000, max_discount_paise: 12000 })).toBe("20% off up to ₹120");
    expect(offerText(t, "en", { kind: "percent", value: 1500, max_discount_paise: 0 })).toBe("15% off");
    expect(offerText(t, "en", { kind: "flat", value: 10000, max_discount_paise: 0 })).toBe("₹100 off");
    expect(offerText(t, "en", { kind: "free_delivery", value: 0, max_discount_paise: 0 })).toBe("Free delivery");
  });
});

describe("keys", () => {
  it("has a message for every coupon problem and surge reason", () => {
    for (const p of ["not_found", "expired", "other_restaurant", "min_order", "used_up", "sold_out", "first_order", "new_here"] as const) {
      expect(t(problemKey(p), { amount: "₹40" })).not.toBe(problemKey(p));
    }
    for (const r of ["rain", "demand", "late_night"] as const) {
      expect(t(surgeKey(r))).not.toBe(surgeKey(r));
    }
  });
  it("splits GST", () => {
    expect(feesTax({ tax_paise: 3140, food_tax_paise: 2600 })).toBe(540);
  });
});

describe("badges", () => {
  const own = { code: "T20", title: "", kind: "percent" as const, value: 2000, max_discount_paise: 0, min_order_paise: 0 };
  const all = { ...own, code: "WELCOME", kind: "free_delivery" as const };
  const b = { everywhere: [all], by_restaurant: { r1: own } };
  it("prefers the restaurant's own offer", () => {
    expect(badgeFor(b, "r1")?.code).toBe("T20");
    expect(badgeFor(b, "r2")?.code).toBe("WELCOME");
    expect(badgeFor(undefined, "r1")).toBeUndefined();
    expect(hasOwnOffer(b, "r1")).toBe(true);
    expect(hasOwnOffer(b, "r2")).toBe(false);
  });
});
