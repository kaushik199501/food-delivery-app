/** Helpers for the Finance page (#25). Weeks run Monday to Sunday, India time. */

const IST_MS = 5.5 * 3600 * 1000;

/** Today's date in India as YYYY-MM-DD. */
export function istDate(now: Date = new Date()): string {
  return new Date(now.getTime() + IST_MS).toISOString().slice(0, 10);
}

function addDays(date: string, n: number): string {
  const d = new Date(`${date}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}

/** The Monday of the week holding date (YYYY-MM-DD). */
export function mondayOf(date: string): string {
  const day = new Date(`${date}T00:00:00Z`).getUTCDay(); // 0 = Sunday
  return addDays(date, -((day + 6) % 7));
}

/** Monday and Sunday of a week, moved by `by` weeks. */
export function week(monday: string, by = 0): { start: string; end: string } {
  const start = addDays(mondayOf(monday), by * 7);
  return { start, end: addDays(start, 6) };
}

/** Last finished week: the one payouts are normally made for. */
export function lastWeek(now: Date = new Date()): string {
  return week(mondayOf(istDate(now)), -1).start;
}

/** True once the week's Sunday has ended in India. */
export function weekOver(monday: string, now: Date = new Date()): boolean {
  return istDate(now) > week(monday).end;
}

/** "21 Dec – 27 Dec 2026" */
export function weekLabel(monday: string): string {
  const { start, end } = week(monday);
  const f = (d: string, year: boolean) =>
    new Intl.DateTimeFormat("en-IN", { day: "numeric", month: "short", ...(year ? { year: "numeric" } : {}), timeZone: "UTC" }).format(new Date(`${d}T00:00:00Z`));
  return `${f(start, false)} – ${f(end, true)}`;
}

/** Basis points (10 = 0.1%) to a percent string and back. */
export function bpsToPercent(bps: number): string {
  return String(bps / 100);
}
export function percentToBps(text: string): number | string {
  const n = Number(text.trim());
  if (text.trim() === "" || !Number.isFinite(n) || n < 0 || n > 20) return "Use a percent between 0 and 20";
  return Math.round(n * 100);
}

/** A UTR the bank gave for a transfer made outside the app. */
export function utrProblem(ref: string): string | null {
  const r = ref.trim();
  if (r.length < 6 || r.length > 40) return "Type the bank reference (UTR), 6 to 40 characters";
  return null;
}
