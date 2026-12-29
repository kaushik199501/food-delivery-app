import type { Coupon } from "@fd/api-client";
import { describe as group, expect, it } from "vitest";

import { couponStatus, describe, emptyCoupon, fromCoupon, toCouponInput } from "./coupons";

const base: Coupon = {
  id: "c1",
  code: "THAKUR20",
  title: "20% off up to ₹120",
  description: "",
  kind: "percent",
  value: 2000,
  max_discount_paise: 12000,
  min_order_paise: 29900,
  funded_by: "restaurant",
  restaurant_id: "r1",
  per_user_limit: 3,
  total_limit: null,
  first_order_only: false,
  is_public: true,
  starts_at: null,
  ends_at: null,
  is_active: true,
  uses: 0,
  discount_given_paise: 0,
  live_now: true,
  self_serve: false,
  stopped: false,
  new_here_only: false,
};

group("coupon form", () => {
  it("round-trips through the form", () => {
    const f = fromCoupon(base);
    expect(f.amount).toBe("20");
    expect(f.maxOff).toBe("120");
    expect(f.minOrder).toBe("299");
    const back = toCouponInput(f);
    expect(back).toMatchObject({ code: "THAKUR20", value: 2000, max_discount_paise: 12000, min_order_paise: 29900, restaurant_id: "r1", total_limit: null });
  });
  it("converts each kind", () => {
    expect(toCouponInput({ ...emptyCoupon, code: " feast100 ", kind: "flat", amount: "100", maxOff: "50" })).toMatchObject({
      code: "FEAST100",
      value: 10000,
      max_discount_paise: 0,
    });
    expect(toCouponInput({ ...emptyCoupon, kind: "free_delivery", fundedBy: "restaurant" })).toMatchObject({ value: 0, funded_by: "platform" });
  });
});

group("describe and status", () => {
  it("describes", () => {
    expect(describe(base)).toBe("20% off up to ₹120 on ₹299+");
    expect(describe({ ...base, kind: "flat", value: 10000, min_order_paise: 0 })).toBe("₹100 off");
    expect(describe({ ...base, kind: "free_delivery", min_order_paise: 0 })).toBe("Free delivery");
  });
  it("works out the status", () => {
    const now = new Date("2027-01-10T10:00:00Z");
    expect(couponStatus(base, now)).toBe("live");
    expect(couponStatus({ ...base, is_active: false }, now)).toBe("off");
    expect(couponStatus({ ...base, ends_at: "2027-01-09T00:00:00Z" }, now)).toBe("ended");
    expect(couponStatus({ ...base, starts_at: "2027-01-11T00:00:00Z" }, now)).toBe("scheduled");
    expect(couponStatus({ ...base, total_limit: 5, uses: 5 }, now)).toBe("used_up");
  });
});
