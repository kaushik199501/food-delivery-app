import type { PosDelivery } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { deliveryState, isBusy, isFailing } from "./pos";

const at = "2027-01-05T10:00:00Z";
const d = (over: Partial<PosDelivery>): PosDelivery => ({
  id: "1",
  event: "order.placed",
  order_code: "AB12",
  order_status: "placed",
  created_at: at,
  delivered_at: null,
  next_at: null,
  attempts: 1,
  response_code: null,
  error: "",
  ...over,
});
const ok = d({ delivered_at: at });
const waiting = d({ next_at: at, attempts: 0 });
const retrying = d({ next_at: at, error: "timeout" });
const lost = d({ error: "response", response_code: 500 });

describe("till messages", () => {
  it("knows where each one stands", () => {
    expect([ok, waiting, retrying, lost].map(deliveryState)).toEqual(["ok", "sending", "retry", "failed"]);
  });
  it("warns only while the latest order isn't getting through", () => {
    expect(isFailing([])).toBe(false);
    expect(isFailing([ok, lost])).toBe(false);
    expect(isFailing([waiting, retrying, ok])).toBe(true);
    expect(isFailing([d({ event: "test", error: "address" }), ok])).toBe(false);
    expect(isBusy([ok, waiting])).toBe(true);
    expect(isBusy([ok, retrying])).toBe(false);
  });
});
