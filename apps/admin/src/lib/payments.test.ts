import { describe, expect, it } from "vitest";

import { kolkataYesterday, payLabel } from "./payments";

describe("payLabel", () => {
  it("says what happened to the money", () => {
    expect(payLabel({ payment_method: "cod", payment_status: "pending" })).toBe("Cash on delivery · collect at the door");
    expect(payLabel({ payment_method: "online", payment_status: "pending" })).toBe("Online · not paid yet");
    expect(payLabel({ payment_method: "online", payment_status: "paid" })).toBe("Online · paid");
    expect(payLabel({ payment_method: "online", payment_status: "refunded", refund_to: "wallet" })).toBe("Online · refunded to wallet");
    expect(payLabel({ payment_method: "online", payment_status: "refunded", refund_to: "source" })).toBe("Online · refunded to original payment");
    expect(payLabel({ payment_method: "wallet", payment_status: "refunded" })).toBe("Wallet · refunded to wallet");
  });
});

describe("kolkataYesterday", () => {
  it("uses the Kolkata calendar", () => {
    // 20:00 UTC on 1 Jan is 01:30 on 2 Jan in Kolkata, so yesterday is 1 Jan.
    expect(kolkataYesterday(new Date("2027-01-01T20:00:00Z"))).toBe("2027-01-01");
    expect(kolkataYesterday(new Date("2027-01-01T10:00:00Z"))).toBe("2026-12-31");
  });
});
