// Sums for the Analytics page (#54). The server sends one row per day and
// zone; every figure on the page is added up from those rows, so the charts,
// the tables and the CSV always agree.
import type { AnalyticsDay, AnalyticsReason, Cohort } from "@fd/api-client";

export type Totals = Omit<AnalyticsDay, "day" | "zone_id">;
/** Everything, orders without a zone, or one zone's id. */
export type ZoneFilter = "" | "none" | (string & {});

const DAY = 86_400_000;
const utc = (day: string) => new Date(`${day}T00:00:00Z`).getTime();
export const addDays = (day: string, n: number) => new Date(utc(day) + n * DAY).toISOString().slice(0, 10);
export const daysBetween = (from: string, to: string) => Math.round((utc(to) - utc(from)) / DAY) + 1;

/** The same number of days just before a range, to compare with. */
export function before(from: string, to: string): { from: string; to: string } {
  return { from: addDays(from, -daysBetween(from, to)), to: addDays(from, -1) };
}

/** Why a range can't be shown, or null. */
export function rangeProblem(from: string, to: string, today: string): string | null {
  if (!from || !to) return "Choose both dates";
  if (from > to) return "The first date is after the last one";
  if (to > today) return "The last date is in the future";
  if (daysBetween(from, to) > 366) return "Choose at most 366 days";
  return null;
}

export const inZone = <T extends { zone_id?: string }>(rows: T[], zone: ZoneFilter) =>
  zone === "" ? rows : rows.filter((r) => (zone === "none" ? !r.zone_id : r.zone_id === zone));

function groupBy<T, K>(rows: T[], key: (r: T) => K): Map<K, T[]> {
  const out = new Map<K, T[]>();
  for (const r of rows) {
    const group = out.get(key(r));
    if (group) group.push(r);
    else out.set(key(r), [r]);
  }
  return out;
}

export function total(rows: AnalyticsDay[]): Totals {
  const t: Totals = { orders: 0, delivered: 0, rejected: 0, cancelled: 0, sales_paise: 0, timed: 0, delivery_seconds: 0, late: 0 };
  for (const r of rows) for (const k of Object.keys(t) as (keyof Totals)[]) t[k] += r[k];
  return t;
}

/** Every day in the range, so a chart has no gaps. */
export function byDay(rows: AnalyticsDay[], from: string, to: string): { day: string; t: Totals }[] {
  const groups = groupBy(rows, (r) => r.day);
  return Array.from({ length: daysBetween(from, to) }, (_, i) => {
    const day = addDays(from, i);
    return { day, t: total(groups.get(day) ?? []) };
  });
}

/** One line per zone, most orders first. */
export function byZone(rows: AnalyticsDay[]): { zone?: string; t: Totals }[] {
  return [...groupBy(rows, (r) => r.zone_id)].map(([zone, r]) => ({ zone, t: total(r) })).sort((a, b) => b.t.orders - a.t.orders);
}

const ratio = (a: number, b: number) => (b ? a / b : null);
/** Average minutes from order to door, or null without rider deliveries. */
export const minutes = (t: Totals) => ratio(t.delivery_seconds / 60, t.timed);
/** Share of orders cancelled or rejected. */
export const lost = (t: Totals) => ratio(t.cancelled + t.rejected, t.orders);
/** Share of rider deliveries within the time first promised. */
export const onTime = (t: Totals) => ratio(t.timed - t.late, t.timed);
export const average = (t: Totals) => ratio(t.sales_paise, t.delivered);

const REASONS: Record<string, string> = {
  no_response: "Restaurant didn't answer in time",
  customer_unreachable: "Customer couldn't be reached",
  items_unavailable: "Dishes not available",
  too_busy: "Kitchen too busy",
  closing_soon: "Kitchen closing soon",
  other: "Other",
  "": "No reason given",
};

/** Why orders were lost, most common first; the same words from several zones count together. */
export function topReasons(rows: AnalyticsReason[], n = 8): { status: AnalyticsReason["status"]; label: string; orders: number }[] {
  return [...groupBy(rows, (r) => `${r.status} ${r.reason}`).values()]
    .map((g) => ({ status: g[0]!.status, label: REASONS[g[0]!.reason] ?? g[0]!.reason, orders: g.reduce((s, r) => s + r.orders, 0) }))
    .sort((a, b) => b.orders - a.orders)
    .slice(0, n);
}

/** "12% more than the 30 days before", or null with nothing to compare. */
export function change(now: number | null, then: number | null, days: number, kind: "percent" | "minutes" | "points"): string | null {
  if (now === null || then === null || (kind === "percent" && then === 0)) return null;
  const than = days === 1 ? "than the day before" : `than the ${days} days before`;
  const diff = kind === "percent" ? ((now - then) / then) * 100 : kind === "points" ? (now - then) * 100 : now - then;
  const n = Math.round(Math.abs(diff));
  if (n === 0) return days === 1 ? "Same as the day before" : `Same as the ${days} days before`;
  if (kind === "minutes") return `${n} min ${diff > 0 ? "slower" : "faster"} ${than}`;
  return `${n.toLocaleString("en-IN")}${kind === "points" ? (n === 1 ? " point" : " points") : "%"} ${diff > 0 ? "more" : "less"} ${than}`;
}

export type CohortRow = { start: string; size: number; back: number[] };
/** Shares (0-1) of each group that ordered again 1, 2, 3... periods later. Starts at the first group with anybody in it. */
export function cohortRows(cohorts: Cohort[]): CohortRow[] {
  const first = cohorts.findIndex((c) => !!c.active[0]);
  return cohorts.slice(first < 0 ? cohorts.length : first).map((c) => {
    const [size = 0, ...later] = c.active;
    return { start: c.start, size, back: later.map((n) => (size ? n / size : 0)) };
  });
}

/** Heat step 0-4 for a share. Fixed steps, so two zones can be compared. */
export const heatStep = (share: number) => (share === 0 ? 0 : share < 0.1 ? 1 : share < 0.2 ? 2 : share < 0.4 ? 3 : 4);

/** A CSV file with a header line. Text a spreadsheet would run as a formula gets a leading quote. */
export function csv(header: string[], rows: (string | number | null)[][]): string {
  const cell = (v: string | number | null) => {
    if (v === null) return "";
    if (typeof v === "number") return String(v);
    const safe = /^[=+\-@\t\r]/.test(v) ? `'${v}` : v;
    return /[",\r\n]/.test(safe) ? `"${safe.replaceAll('"', '""')}"` : safe;
  };
  return [header, ...rows].map((r) => r.map(cell).join(",")).join("\r\n") + "\r\n";
}

const round1 = (n: number | null) => (n === null ? null : Math.round(n * 10) / 10);
/** The file behind "Download CSV": one line per day and zone, amounts in rupees. */
export function analyticsCsv(rows: AnalyticsDay[], zoneName: (id?: string) => string): string {
  return csv(
    ["Day", "Zone", "Orders", "Delivered", "Cancelled", "Rejected", "Sales (INR)", "Brought by riders", "Average delivery minutes", "Late"],
    rows.map((r) => [r.day, zoneName(r.zone_id), r.orders, r.delivered, r.cancelled, r.rejected, r.sales_paise / 100, r.timed, round1(minutes(r)), r.late]),
  );
}

export function cohortCsv(cohorts: Cohort[], by: "week" | "month"): string {
  const most = Math.max(0, ...cohorts.map((c) => c.active.length - 1));
  return csv(
    [`First order in the ${by} of`, "New customers", ...Array.from({ length: most }, (_, i) => `Ordered ${i + 1} ${by}${i ? "s" : ""} later`)],
    cohorts.map((c) => [c.start, ...c.active]),
  );
}
