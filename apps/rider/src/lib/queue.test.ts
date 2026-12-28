import { describe, expect, it } from "vitest";

import { enqueue, isNetworkError, outcomeOf, type QueuedAction } from "./queue";

describe("offline queue", () => {
  it("keeps one action per kind and order, newest wins", () => {
    let q: QueuedAction[] = [];
    q = enqueue(q, { kind: "deliver", orderId: "a", code: "A1", otp: "1111", at: 1 });
    q = enqueue(q, { kind: "call", orderId: "a", at: 2 });
    q = enqueue(q, { kind: "deliver", orderId: "a", code: "A1", otp: "2222", at: 3 });
    expect(q).toHaveLength(2);
    expect(q[1]).toMatchObject({ kind: "deliver", otp: "2222" });
  });

  it("retries on no network or a server hiccup, drops what's already applied", () => {
    expect(outcomeOf({ networkError: true })).toBe("retry");
    expect(outcomeOf({ status: 503 })).toBe("retry");
    expect(outcomeOf({ status: 200 })).toBe("done");
    expect(outcomeOf({ status: 409, code: "invalid_transition" })).toBe("done");
    expect(outcomeOf({ status: 409, code: "trip_over" })).toBe("done");
    expect(outcomeOf({ status: 400, code: "wrong_otp" })).toBe("rejected");
  });

  it("tells network failures from answers", () => {
    expect(isNetworkError(new TypeError("Network request failed"))).toBe(true);
    expect(isNetworkError(new Error("boom"))).toBe(false);
  });
});
