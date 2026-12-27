import { describe, expect, it } from "vitest";

import { outcomeText, previewCancel, refundUseText } from "./cancel";

const bill = { items_total_paise: 60000, restaurant_discount_paise: 10000, total_paise: 70000 } as never;
const g = { restaurant_fault_penalty_pct: 10 };

describe("previewCancel", () => {
  it("before the kitchen starts, a paid order goes back in full", () => {
    expect(previewCancel({ status: "placed", payment_status: "paid", bill }, "customer", g)).toEqual(["The customer gets ₹700 back."]);
  });
  it("after it starts, the fault decides", () => {
    expect(previewCancel({ status: "accepted", payment_status: "paid", bill }, "customer", g)).toEqual([
      "No refund: the customer keeps paying ₹700.",
      "The restaurant is paid for the food it made.",
    ]);
    expect(previewCancel({ status: "ready", payment_status: "paid", bill }, "restaurant", g)).toEqual([
      "The customer gets ₹700 back.",
      "The restaurant pays a ₹50 penalty (10% of the food).",
    ]);
    expect(previewCancel({ status: "picked_up", payment_status: "pending", bill }, "rider", g)).toEqual([
      "Nothing to refund (not paid yet or cash).",
      "We pay the restaurant for the food it made.",
    ]);
  });
});

describe("texts", () => {
  it("summarises use and outcome", () => {
    expect(refundUseText({ count: 2, paise: 64000, limit_count: 3, limit_paise: 100000, over: false })).toBe("2 of 3 refunds, ₹640 of ₹1,000 this month");
    expect(outcomeText({ fault: "restaurant", refund_paise: 70000, restaurant_compensated: false, restaurant_penalty_paise: 5000 })).toEqual([
      "Caused by: the restaurant",
      "Refunded ₹700",
      "Restaurant penalty ₹50",
    ]);
    expect(outcomeText({})).toEqual([]);
  });
});
