import type { PosDelivery } from "@fd/api-client";

export type DeliveryState = "ok" | "sending" | "retry" | "failed";

/** Where one message to the till stands. */
export function deliveryState(d: PosDelivery): DeliveryState {
  if (d.delivered_at) return "ok";
  if (!d.next_at) return "failed";
  return d.error ? "retry" : "sending";
}

/** Orders aren't getting through: the last one that has an answer failed. */
export function isFailing(ds: PosDelivery[]): boolean {
  const last = ds.find((d) => d.event !== "test" && deliveryState(d) !== "sending");
  return !!last && deliveryState(last) !== "ok";
}

/** Still something on its way, so the page should look again soon. */
export const isBusy = (ds: PosDelivery[]) => ds.some((d) => deliveryState(d) === "sending");
