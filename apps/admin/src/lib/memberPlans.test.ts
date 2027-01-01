import type { AdminMemberPlan } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { describePlan, emptyPlan, fromPlan, toPlanInput } from "./memberPlans";

const plan: AdminMemberPlan = {
  id: "p1",
  name: "Plus",
  price_paise: 14950,
  days: 30,
  free_delivery: true,
  free_delivery_min_paise: 19900,
  discount_bps: 750,
  discount_max_paise: 7500,
  discount_min_paise: 0,
  refund_days: 7,
  is_active: true,
  members: 3,
};

describe("membership plan form", () => {
  it("goes there and back", () => {
    expect({ ...toPlanInput(fromPlan(plan)), id: "p1", members: 3 }).toEqual(plan);
    expect(toPlanInput({ ...emptyPlan, freeDelivery: false, percent: "" })).toMatchObject({ free_delivery_min_paise: 0, discount_bps: 0 });
  });
  it("describes the benefits", () => {
    expect(describePlan(plan)).toBe("Free delivery on ₹199+ · 7.5% off up to ₹75");
  });
});
