import { describe, expect, it } from "vitest";

import { chargeState, sortForAnswer } from "./complaints";

describe("complaints", () => {
  it("labels what a complaint costs the restaurant", () => {
    expect(chargeState({ status: "resolved", restaurant_status: "pending", restaurant_charge_paise: 100 }).key).toBe("rest.comp.pending");
    expect(chargeState({ status: "open", restaurant_status: "none", restaurant_charge_paise: 0 }).key).toBe("rest.comp.reviewing");
    expect(chargeState({ status: "rejected", restaurant_status: "none", restaurant_charge_paise: 0 }).key).toBe("rest.comp.noCharge");
  });

  it("puts the ones waiting for an answer first", () => {
    const out = sortForAnswer([{ restaurant_status: "accepted" as const }, { restaurant_status: "pending" as const }]);
    expect(out[0]!.restaurant_status).toBe("pending");
  });
});
