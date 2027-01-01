import type { Order, TripStop } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { cashToCollect, currentOrder, navigationUrls, nextStop, secondsLeft, stepOf } from "./trip";

const order = (id: string, status: Order["status"]) => ({ id, status }) as Order;

describe("trip helpers", () => {
  it("maps order status to the rider's step", () => {
    expect(stepOf(order("a", "accepted"))).toBe("to_restaurant");
    expect(stepOf(order("a", "ready"))).toBe("to_restaurant");
    expect(stepOf(order("a", "picked_up"))).toBe("to_customer");
    expect(stepOf(order("a", "delivered"))).toBe("done");
    expect(stepOf(order("a", "cancelled"))).toBe("cancelled");
  });

  it("counts offer seconds down to zero, never below", () => {
    const now = Date.parse("2027-01-01T10:00:00Z");
    expect(secondsLeft("2027-01-01T10:00:29.200Z", now)).toBe(30);
    expect(secondsLeft("2027-01-01T09:59:00Z", now)).toBe(0);
  });

  it("builds navigation links", () => {
    const u = navigationUrls(22.55, 88.35, "Thakurbari Kitchen");
    expect(u.primary).toBe("google.navigation:q=22.55,88.35&mode=l");
    expect(u.fallback).toBe("geo:22.55,88.35?q=22.55,88.35(Thakurbari%20Kitchen)");
  });

  it("asks for cash only on cash-on-delivery orders", () => {
    const bill = { total_paise: 43340 } as Order["bill"];
    expect(cashToCollect({ payment_method: "cod", bill })).toBe(43340);
    expect(cashToCollect({ payment_method: "online", bill })).toBe(0);
  });

  it("leads through the stops of a shared trip", () => {
    const stop = (kind: TripStop["kind"], order_id: string) => ({ kind, order_id, done: false }) as TripStop;
    const stops = [stop("pickup", "b"), stop("pickup", "a"), stop("drop", "a"), stop("drop", "b")];
    expect(currentOrder([order("a", "ready"), order("b", "accepted")], stops)?.id).toBe("b");
    expect(currentOrder([order("a", "ready"), order("b", "picked_up")], stops)?.id).toBe("a");
    expect(currentOrder([order("a", "picked_up"), order("b", "picked_up")], stops)?.id).toBe("a");
    expect(nextStop([order("a", "delivered"), order("b", "picked_up")], stops)).toMatchObject({ kind: "drop", order_id: "b" });
    // The rider may open the other order, until it is finished.
    expect(currentOrder([order("a", "picked_up"), order("b", "picked_up")], stops, "b")?.id).toBe("b");
    expect(currentOrder([order("a", "picked_up"), order("b", "delivered")], stops, "b")?.id).toBe("a");
  });

  it("finds the open order even without stops", () => {
    expect(currentOrder([order("old", "delivered"), order("b", "ready")], [])?.id).toBe("b");
    expect(currentOrder([order("x", "delivered")], [])).toBeUndefined();
  });
});
