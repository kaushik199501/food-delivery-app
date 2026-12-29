import type { AdminShift, BoostReason, ShiftInput } from "@fd/api-client";

export const BOOST_LABEL: Record<BoostReason, string> = { rain: "Rain", demand: "High demand", late_night: "Late night", festival: "Festival" };

export interface ShiftForm {
  zoneId: string;
  date: string;
  start: string;
  end: string;
  days: string;
  seats: string;
  bonus: string;
}

/** Turns the form (rupees, text) into the API body, or says what to fix. */
export function shiftBody(f: ShiftForm): ShiftInput | string {
  const [days, seats, bonus] = [Number(f.days), Number(f.seats), Math.round(Number(f.bonus || 0) * 100)];
  if (!f.date || !f.start || !f.end) return "Pick the date, start and end time";
  const h = hoursOf(f.start, f.end);
  if (h < 1 || h > 12) return "A shift is 1 to 12 hours long";
  if (!Number.isInteger(days) || days < 1 || days > 14) return "Repeat on 1 to 14 days";
  if (!Number.isInteger(seats) || seats < 1 || seats > 500) return "Riders needed must be 1 to 500";
  if (!Number.isFinite(bonus) || bonus < 0 || bonus > 200000) return "The bonus must be ₹0 to ₹2,000";
  return { zone_id: f.zoneId || null, date: f.date, start: f.start, end: f.end, days, seats, bonus_paise: bonus };
}

/** Hours between two times; an end before the start is the next morning. */
export function hoursOf(start: string, end: string): number {
  const m = (t: string) => Number(t.slice(0, 2)) * 60 + Number(t.slice(3, 5));
  const d = m(end) - m(start);
  return (d > 0 ? d : d + 1440) / 60;
}

export type ShiftState = "upcoming" | "running" | "over" | "cancelled";

export function shiftState(s: Pick<AdminShift, "starts_at" | "ends_at" | "cancelled_at">, now: number): ShiftState {
  if (s.cancelled_at) return "cancelled";
  if (Date.parse(s.ends_at) <= now) return "over";
  return Date.parse(s.starts_at) <= now ? "running" : "upcoming";
}

const part = (o: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat("en-IN", { timeZone: "Asia/Kolkata", ...o });

/** "Tue, 5 Jan" and "6:00 pm to 10:00 pm", in India time. */
export function shiftDay(s: Pick<AdminShift, "starts_at">): string {
  return part({ weekday: "short", day: "numeric", month: "short" }).format(new Date(s.starts_at));
}
export function shiftHours(s: Pick<AdminShift, "starts_at" | "ends_at">): string {
  const f = part({ hour: "numeric", minute: "2-digit" });
  return `${f.format(new Date(s.starts_at))} to ${f.format(new Date(s.ends_at))}`;
}
