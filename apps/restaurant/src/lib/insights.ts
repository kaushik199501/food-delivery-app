import type { DishSales, MenuCategory, MenuVisitDay } from "@fd/api-client";

export type Funnel = { menu: number; cart: number; ordered: number; since: string | null };

/**
 * People at each step. Only days with visits count, so orders from before we
 * counted visits can't make the last step look better than it is.
 */
export function funnel(visits: MenuVisitDay[], buyers: { day: string; people: number }[]): Funnel {
  const counted = visits.filter((d) => d.menu > 0);
  const ordered = new Map(buyers.map((b) => [b.day, b.people]));
  return {
    menu: counted.reduce((n, d) => n + d.menu, 0),
    cart: counted.reduce((n, d) => n + d.cart, 0),
    ordered: counted.reduce((n, d) => n + (ordered.get(d.day) ?? 0), 0),
    since: counted[0]?.day ?? null,
  };
}

export const share = (part: number, whole: number) => (whole > 0 ? Math.min(100, Math.round((part / whole) * 100)) : 0);

/** The step losing the most people, once there are enough visits to tell. */
export function weakStep(f: Funnel): "menu" | "cart" | null {
  if (f.menu < 50) return null;
  if (share(f.cart, f.menu) < 20) return "menu";
  if (share(f.ordered, f.cart) < 40) return "cart";
  return null;
}

/** Shade 0 (nothing) to 4 (as busy as it gets). */
export function heat(n: number, max: number): number {
  return n <= 0 || max <= 0 ? 0 : Math.max(1, Math.ceil((n / max) * 4));
}

/** First and last hour with orders on any day, so the grid leaves out the night. */
export function hourSpan(week: number[][]): [number, number] | null {
  const busy = Array.from({ length: 24 }, (_, h) => h).filter((h) => week.some((d) => (d[h] ?? 0) > 0));
  return busy.length ? [busy[0]!, busy[busy.length - 1]!] : null;
}

/** The busiest weekday-and-hour pairs. */
export function busiest(week: number[][], n = 3): { day: number; hour: number }[] {
  return week
    .flatMap((hours, day) => hours.map((count, hour) => ({ day, hour, count })))
    .filter((c) => c.count > 0)
    .sort((a, b) => b.count - a.count || a.day - b.day || a.hour - b.hour)
    .slice(0, n)
    .map(({ day, hour }) => ({ day, hour }));
}

/** Dishes on sale now that sold least, unsold ones first. */
export function leastSold(menu: MenuCategory[], sold: DishSales[], n = 5): { name: string; quantity: number }[] {
  const by = new Map(sold.map((d) => [d.name, d.quantity]));
  const names = [...new Set(menu.flatMap((c) => c.items.filter((i) => i.is_available).map((i) => i.name)))];
  if (names.length <= n) return []; // a short menu has no slow half
  return names
    .map((name) => ({ name, quantity: by.get(name) ?? 0 }))
    .sort((a, b) => a.quantity - b.quantity)
    .slice(0, n);
}
