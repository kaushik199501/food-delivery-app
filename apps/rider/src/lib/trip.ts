import type { Order, TripStop } from "@fd/api-client";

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

const active = (o: Order) => stepOf(o) !== "done" && stepOf(o) !== "cancelled";

/**
 * The order to show: the one the rider tapped, else the next stop's (the
 * dispatcher's order of stops), else whichever is still open. A tap counts
 * only while that order is open.
 */
export function currentOrder(orders: Order[], stops: TripStop[], picked?: string | null): Order | undefined {
  const open = orders.filter(active);
  return open.find((o) => o.id === picked) ?? open.find((o) => o.id === nextStop(orders, stops)?.order_id) ?? open[0];
}

/** Whether a stop is behind the rider. Orders know first; dispatch hears a moment later. */
export function stopDone(s: TripStop, orders: Pick<Order, "id" | "status">[]): boolean {
  const o = orders.find((x) => x.id === s.order_id);
  if (!o) return s.done;
  return s.kind === "pickup" ? stepOf(o) !== "to_restaurant" : stepOf(o) === "done";
}

/** The first stop not done yet. */
export function nextStop(orders: Pick<Order, "id" | "status">[], stops: TripStop[]): TripStop | undefined {
  return stops.find((s) => !stopDone(s, orders));
}
