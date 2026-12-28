import type { Sales } from "@fd/api-client";

/** Bar heights as a share of the tallest bar (0-100), so a chart always fills its box. */
export function barHeights(values: number[]): number[] {
  const max = Math.max(0, ...values);
  return values.map((v) => (max > 0 ? Math.round((v / max) * 100) : 0));
}

/** The busiest hours of the day (up to n, busiest first), for "your rush is 1-2 pm". */
export function peakHours(hours: number[], n = 3): number[] {
  return hours
    .map((count, hour) => ({ hour, count }))
    .filter((h) => h.count > 0)
    .sort((a, b) => b.count - a.count || a.hour - b.hour)
    .slice(0, n)
    .map((h) => h.hour);
}

/** "1 pm"-style label for an hour of the day in the user's language. */
export function hourLabel(locale: string, hour: number): string {
  return new Intl.DateTimeFormat(`${locale}-IN`, { hour: "numeric", timeZone: "Asia/Kolkata" }).format(
    new Date(`2026-01-01T${String(hour).padStart(2, "0")}:00:00+05:30`),
  );
}

/** Whole-number percent. */
export function percent(rate: number): number {
  return Math.round(rate * 100);
}

/** True when there's nothing to chart yet (a brand-new restaurant). */
export function isEmpty(s: Sales): boolean {
  return s.orders === 0 && s.rejected === 0 && s.cancelled === 0;
}
