import type { Shift } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

export interface ShiftDay {
  key: string;
  date: Date;
  shifts: Shift[];
}

const dayKey = (d: Date) => `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;

/** Groups shifts (soonest first) under the day they start. */
export function byDay(shifts: Shift[]): ShiftDay[] {
  const out: ShiftDay[] = [];
  for (const s of shifts) {
    const date = new Date(s.starts_at);
    const key = dayKey(date);
    const last = out.at(-1);
    if (last?.key === key) last.shifts.push(s);
    else out.push({ key, date, shifts: [s] });
  }
  return out;
}

/** "today" and "tomorrow" have words; other days show the date. */
export function dayWord(date: Date, now: Date): MessageKey | null {
  if (dayKey(date) === dayKey(now)) return "rider.shifts.today";
  const next = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  return dayKey(date) === dayKey(next) ? "rider.shifts.tomorrow" : null;
}

/** Whether the rider can still give a booked place back. */
export function canCancel(s: Shift, cancelMinutes: number, now: number): boolean {
  return s.status === "booked" && Date.parse(s.starts_at) - now >= cancelMinutes * 60_000;
}

/** Whether a booked shift is running. */
export function isOn(s: Shift, now: number): boolean {
  return Date.parse(s.starts_at) <= now && now < Date.parse(s.ends_at);
}

/** What the list looks like right after tapping Book or Cancel. */
export function withBooking(shifts: Shift[], id: string, booked: boolean): Shift[] {
  return shifts.map((s) => (s.id === id ? { ...s, status: booked ? "booked" : "open", seats_left: Math.max(0, s.seats_left + (booked ? -1 : 1)) } : s));
}

const REASONS = ["rain", "demand", "late_night", "festival"] as const;
type Reason = (typeof REASONS)[number];

/** A reason we have words for; anything else (e.g. traffic) reads as a rush. */
export function payReason(reason: string | undefined): Reason {
  return REASONS.find((r) => r === reason) ?? "demand";
}
