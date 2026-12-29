import { describe, expect, it } from "vitest";

import { caseText, riderText } from "./fraud";

const account = { id: "a", name: "", phone: "", state: "ok" as const, orders: 1, spent_paise: 0, refunds: 0, refund_paise: 0 };

describe("fraud texts", () => {
  it("says what each check found", () => {
    expect(caseText({ kind: "shared_phone", detail: {}, accounts: [account, account, account] })).toMatch(/^3 accounts ordered from the same phone/);
    expect(caseText({ kind: "coupon_door", detail: { address: "18 Park Street", codes: ["WELCOME"], discount_paise: 1500000 }, accounts: [account] })).toContain("WELCOME in 30 days, ₹15,000 off");
    expect(caseText({ kind: "refunds", detail: { refunds: 3, orders: 4, refund_paise: 45050 }, accounts: [account] })).toContain("3 refunded complaints in 30 days on 4 delivered orders, ₹450.5");
  });

  it("describes false positions", () => {
    expect(riderText({ mocked: 1, jumps: 0, worst_kmh: 0 })).toBe("1 position came from a fake GPS app.");
    expect(riderText({ mocked: 2, jumps: 1, worst_kmh: 1200 })).toBe("2 positions came from a fake GPS app, and 1 jump no vehicle can make, the fastest at 1,200 km/h.");
  });
});
