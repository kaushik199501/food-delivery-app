import type { Order, Role } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { applyChange, columns, isLate, isManager, isOwner, newArrivals, restaurantIds } from "./board";

function order(id: string, status: Order["status"], placedMinAgo: number, extra: Partial<Order> = {}): Order {
  const now = Date.parse("2027-01-10T12:00:00Z");
  return {
    id,
    code: id.toUpperCase(),
    status,
    restaurant_id: "r1",
    restaurant_name: "Kitchen",
    restaurant_lat: 0,
    restaurant_lng: 0,
    items: [],
    bill: { items_total_paise: 0, delivery_fee_paise: 0, platform_fee_paise: 0, tax_paise: 0, tip_paise: 0, discount_paise: 0, total_paise: 0, distance_m: 0 },
    payment_method: "cod",
    payment_status: "pending",
    placed_at: new Date(now - placedMinAgo * 60000).toISOString(),
    ...extra,
  } as Order;
}
const NOW = Date.parse("2027-01-10T12:00:00Z");

describe("board", () => {
  it("puts orders in columns, oldest first", () => {
    const c = columns([order("b", "placed", 1), order("a", "placed", 5), order("c", "accepted", 9), order("d", "ready", 2)]);
    expect(c.new.map((o) => o.id)).toEqual(["a", "b"]);
    expect(c.preparing.map((o) => o.id)).toEqual(["c"]);
    expect(c.ready.map((o) => o.id)).toEqual(["d"]);
  });

  it("alerts only for new orders not seen before", () => {
    const orders = [order("a", "placed", 1), order("b", "placed", 1), order("c", "accepted", 1)];
    expect(newArrivals(new Set(["a"]), orders)).toEqual(["b"]);
  });

  it("flags orders waiting too long", () => {
    expect(isLate(order("a", "placed", 2), NOW)).toBe(false);
    expect(isLate(order("a", "placed", 3), NOW)).toBe(true);
    const acceptedAt = new Date(NOW - 16 * 60000).toISOString();
    expect(isLate(order("a", "accepted", 20, { accepted_at: acceptedAt, prep_time_minutes: 15 }), NOW)).toBe(true);
    expect(isLate(order("a", "accepted", 20, { accepted_at: acceptedAt, prep_time_minutes: 20 }), NOW)).toBe(false);
  });

  it("applies a change before the server answers", () => {
    const orders = [order("a", "placed", 1), order("b", "accepted", 5)];
    const accepted = applyChange(orders, "a", "accepted", 15);
    expect(accepted[0]?.status).toBe("accepted");
    expect(accepted[0]?.prep_time_minutes).toBe(15);
    expect(applyChange(orders, "a", "rejected").map((o) => o.id)).toEqual(["b"]);
    expect(applyChange(orders, "b", "picked_up").map((o) => o.id)).toEqual(["a"]);
    expect(orders[0]?.status).toBe("placed"); // the original is untouched for rollback
  });

  it("reads restaurants from roles", () => {
    const roles = [
      { name: "restaurant_owner" as const, scope: "r1" },
      { name: "restaurant_staff" as const, scope: "r2" },
      { name: "restaurant_staff" as const, scope: "r1" },
      { name: "customer" as const },
    ];
    expect(restaurantIds(roles)).toEqual(["r1", "r2"]);
    expect(isOwner(roles, "r1")).toBe(true);
    expect(isOwner(roles, "r2")).toBe(false);
  });

  it("gives managers more than the kitchen and less than owners", () => {
    const roles: Role[] = [{ name: "restaurant_manager", scope: "r1" }, { name: "restaurant_staff", scope: "r2" }];
    expect(restaurantIds(roles)).toEqual(["r1", "r2"]);
    expect([isManager(roles, "r1"), isOwner(roles, "r1"), isManager(roles, "r2")]).toEqual([true, false, false]);
    expect(isManager([{ name: "restaurant_owner", scope: "r1" }], "r1")).toBe(true);
  });
});
