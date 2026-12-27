import type { Order } from "@fd/api-client";

/** Where the rider is in a delivery. */
export type Step = "to_restaurant" | "to_customer" | "done" | "cancelled";

export function stepOf(o: Pick<Order, "status">): Step {
  switch (o.status) {
    case "picked_up":
      return "to_customer";
    case "delivered":
      return "done";
    case "cancelled":
    case "rejected":
      return "cancelled";
    default:
      return "to_restaurant";
  }
}

/** Whole seconds left on an offer, never negative. */
export function secondsLeft(expiresAt: string, now: number): number {
  return Math.max(0, Math.ceil((Date.parse(expiresAt) - now) / 1000));
}

/**
 * Opens turn-by-turn navigation in whatever maps app the phone has
 * (Google Maps on almost every Android phone). The geo: link is the fallback.
 */
export function navigationUrls(lat: number, lng: number, label: string): { primary: string; fallback: string } {
  const q = `${lat},${lng}`;
  return {
    primary: `google.navigation:q=${q}&mode=l`,
    fallback: `geo:${q}?q=${q}(${encodeURIComponent(label)})`,
  };
}

/** Cash the rider must collect at the door: the whole bill for cash on delivery, else nothing. */
export function cashToCollect(o: Pick<Order, "payment_method" | "bill">): number {
  return o.payment_method === "cod" ? o.bill.total_paise : 0;
}

/** The current trip: the one in progress first, then the newest. */
export function currentTrip(orders: Order[], busyOrderId?: string): Order | undefined {
  return orders.find((o) => o.id === busyOrderId) ?? orders.find((o) => stepOf(o) !== "done" && stepOf(o) !== "cancelled");
}
