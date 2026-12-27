import type { Slot } from "@fd/api-client";

export type Range = { opens: string; closes: string };
export type Day = { open: boolean; ranges: Range[] };
export type Week = { alwaysOpen: boolean; days: Day[] }; // days[0] = Sunday

export const MAX_RANGES = 3;
const DEFAULT_RANGE: Range = { opens: "11:00", closes: "23:00" };

/** Server slots → the form. No slots means open all day. */
export function toWeek(slots: Slot[]): Week {
  const days: Day[] = Array.from({ length: 7 }, () => ({ open: false, ranges: [] }));
  for (const s of [...slots].sort((a, b) => a.opens.localeCompare(b.opens))) {
    days[s.day]!.open = true;
    days[s.day]!.ranges.push({ opens: s.opens, closes: s.closes });
  }
  for (const d of days) if (!d.open) d.ranges = [{ ...DEFAULT_RANGE }];
  return { alwaysOpen: slots.length === 0, days };
}

/** The form → server slots. */
export function toSlots(w: Week): Slot[] {
  if (w.alwaysOpen) return [];
  return w.days.flatMap((d, day) => (d.open ? d.ranges.map((r) => ({ day, opens: r.opens, closes: r.closes })) : []));
}

const mins = (hm: string) => Number(hm.slice(0, 2)) * 60 + Number(hm.slice(3, 5));

/** A problem to show before saving, as an i18n key; the server checks again. */
export function weekProblem(w: Week): "rest.hours.errNone" | "rest.hours.errSame" | "rest.hours.errOverlap" | null {
  if (w.alwaysOpen) return null;
  const slots = toSlots(w);
  if (slots.length === 0) return "rest.hours.errNone";
  const spans: [number, number][] = [];
  for (const s of slots) {
    const o = mins(s.opens);
    let c = mins(s.closes);
    if (o === c) return "rest.hours.errSame";
    if (c < o) c += 1440; // past midnight
    spans.push([s.day * 1440 + o, s.day * 1440 + c]);
  }
  spans.sort((a, b) => a[0] - b[0]);
  for (let i = 0; i < spans.length; i++) {
    const next = spans[(i + 1) % spans.length]!;
    const nextStart = i === spans.length - 1 ? next[0] + 7 * 1440 : next[0];
    if (spans.length > 1 && spans[i]![1] > nextStart) return "rest.hours.errOverlap";
  }
  return null;
}

/** "Same as Monday": copy one day's hours to every day. */
export function copyToAll(w: Week, from: number): Week {
  const src = w.days[from]!;
  return { ...w, days: w.days.map(() => ({ open: src.open, ranges: src.ranges.map((r) => ({ ...r })) })) };
}

/** Whether a range runs past midnight, to label it "(next day)". */
export const pastMidnight = (r: Range) => mins(r.closes) < mins(r.opens);
