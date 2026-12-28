import type { Order } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { maxRefund, parseRupees } from "./orderActions";

const o = (p: Partial<Order>) => ({ bill: { total_paise: 50000 }, refund_paise: 0, payment_status: "paid", ...p }) as Order;

describe("order actions", () => {
  it("caps refunds at what was paid", () => {
    expect(maxRefund(o({}))).toBe(50000);
    expect(maxRefund(o({ refund_paise: 20000 }))).toBe(30000);
    expect(maxRefund(o({ payment_status: "pending" }))).toBe(0);
  });
  it("reads rupees", () => {
    expect(parseRupees("120")).toBe(12000);
    expect(parseRupees("₹1,200.5")).toBe(120050);
    expect(parseRupees("12.345")).toBeNull();
    expect(parseRupees("abc")).toBeNull();
  });
});
