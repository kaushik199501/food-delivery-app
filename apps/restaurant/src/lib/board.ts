import type { Order, OrderStatus, Role } from "@fd/api-client";

export type Column = "new" | "preparing" | "ready";

const columnOf: Partial<Record<OrderStatus, Column>> = { placed: "new", accepted: "preparing", ready: "ready" };

/** Splits the open orders into the board's three columns, oldest first. */
export function columns(orders: Order[]): Record<Column, Order[]> {
  const out: Record<Column, Order[]> = { new: [], preparing: [], ready: [] };
  for (const o of orders) {
    const c = columnOf[o.status];
    if (c) out[c].push(o);
  }
  for (const list of Object.values(out)) list.sort((a, b) => a.placed_at.localeCompare(b.placed_at));
  return out;
}

/** New orders the kitchen hasn't been alerted about yet. */
export function newArrivals(seen: ReadonlySet<string>, orders: Order[]): string[] {
  return orders.filter((o) => o.status === "placed" && !seen.has(o.id)).map((o) => o.id);
}

export function minutesSince(iso: string | undefined, now: number): number {
  if (!iso) return 0;
  return Math.max(0, Math.floor((now - Date.parse(iso)) / 60000));
}

/** An order needs attention: waiting over 3 minutes to be accepted, or past its prep time. */
export function isLate(o: Order, now: number): boolean {
  if (o.status === "placed") return minutesSince(o.placed_at, now) >= 3;
  if (o.status === "accepted") return minutesSince(o.accepted_at, now) > (o.prep_time_minutes ?? 20);
  return false;
}

/** Restaurant IDs this user works for, from their scoped roles. */
export function restaurantIds(roles: Role[]): string[] {
  const ids = roles
    .filter((r) => (r.name === "restaurant_owner" || r.name === "restaurant_manager" || r.name === "restaurant_staff") && r.scope)
    .map((r) => r.scope as string);
  return [...new Set(ids)];
}

export function isOwner(roles: Role[], restaurantId: string): boolean {
  return roles.some((r) => (r.name === "restaurant_owner" && r.scope === restaurantId) || r.name === "admin");
}

/** Owners and managers: menu, hours, reviews, complaints, party prices and sales. */
export function isManager(roles: Role[], restaurantId: string): boolean {
  return isOwner(roles, restaurantId) || roles.some((r) => r.name === "restaurant_manager" && r.scope === restaurantId);
}

/** Who may open each dashboard page; pages not listed are for everyone, the kitchen included. */
export const PAGE_ACCESS: Record<string, "owner" | "manager"> = {
  "/parties": "manager",
  "/hours": "manager",
  "/reviews": "manager",
  "/complaints": "manager",
  "/sales": "manager",
  "/insights": "manager",
  "/offers": "owner",
  "/ads": "owner",
  "/payouts": "owner",
  "/team": "owner",
  "/pos": "owner",
};

/** What the board looks like right after a button press, before the server answers. */
export function applyChange(orders: Order[], id: string, to: OrderStatus, prepMinutes?: number): Order[] {
  const now = new Date().toISOString();
  if (to === "rejected" || to === "picked_up" || to === "cancelled") return orders.filter((o) => o.id !== id);
  return orders.map((o) => {
    if (o.id !== id) return o;
    const next: Order = { ...o, status: to };
    if (to === "accepted") {
      next.accepted_at = now;
      if (prepMinutes) next.prep_time_minutes = prepMinutes;
    }
    if (to === "ready") next.ready_at = now;
    return next;
  });
}

export const PREP_CHOICES = [10, 15, 20, 30, 45] as const;
export const REJECT_REASONS = ["items_unavailable", "too_busy", "closing_soon", "other"] as const;
export type RejectReason = (typeof REJECT_REASONS)[number];

/**
 * Whole minutes left before an unanswered order is rejected for the kitchen
 * and the customer refunded (#29), or null once it's accepted or when the
 * admin has turned auto-reject off.
 */
export function acceptLeft(o: Order, now: number, acceptMinutes: number | undefined): number | null {
  if (o.status !== "placed" || !acceptMinutes) return null;
  const ms = Date.parse(o.placed_at) + acceptMinutes * 60_000 - now;
  return Math.max(0, Math.ceil(ms / 60_000));
}
