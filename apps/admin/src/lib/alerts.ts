import type { RestaurantAlert } from "@fd/api-client";

/** One line saying what happened and what to do about it. */
export function alertText(a: Pick<RestaurantAlert, "kind" | "misses">): string {
  const orders = a.misses === 1 ? "1 order" : `${a.misses} orders`;
  return a.kind === "paused"
    ? `Paused after ${orders} weren't accepted in time. Call the restaurant; they switch themselves back on from their dashboard.`
    : `${orders} weren't accepted in time. Call the restaurant before it's paused.`;
}

/** Pauses first, then the newest. */
export function sortAlerts(list: RestaurantAlert[]): RestaurantAlert[] {
  return [...list].sort((a, b) => (a.kind === b.kind ? b.created_at.localeCompare(a.created_at) : a.kind === "paused" ? -1 : 1));
}
