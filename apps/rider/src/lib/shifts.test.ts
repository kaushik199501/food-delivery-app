import type { Shift } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { byDay, canCancel, dayWord, isOn, payReason, withBooking } from "./shifts";

const shift = (id: string, from: Date, status: Shift["status"] = "open"): Shift => ({
  id,
  status,
  starts_at: from.toISOString(),
  ends_at: new Date(from.getTime() + 4 * 3600_000).toISOString(),
  bonus_paise: 0,
  seats_left: 1,
  online_minutes: 0,
});

describe("shifts", () => {
  const now = new Date(2027, 0, 5, 10, 0);
  const at = (day: number, hour: number) => new Date(2027, 0, day, hour, 0);

  it("groups by the day they start", () => {
    const days = byDay([shift("a", at(5, 12)), shift("b", at(5, 21)), shift("c", at(6, 12))]);
    expect(days.map((d) => d.shifts.map((s) => s.id))).toEqual([["a", "b"], ["c"]]);
    expect(days.map((d) => dayWord(d.date, now))).toEqual(["rider.shifts.today", "rider.shifts.tomorrow"]);
    expect(dayWord(at(9, 1), now)).toBeNull();
  });

  it("lets a rider cancel only in time", () => {
    expect(canCancel(shift("a", at(5, 11), "booked"), 60, now.getTime())).toBe(true);
    expect(canCancel(shift("a", at(5, 11), "booked"), 61, now.getTime())).toBe(false);
    expect(canCancel(shift("a", at(5, 20)), 60, now.getTime())).toBe(false);
  });

  it("knows a running shift", () => {
    expect(isOn(shift("a", at(5, 9), "booked"), now.getTime())).toBe(true);
    expect(isOn(shift("a", at(5, 6), "booked"), now.getTime())).toBe(false);
  });

  it("shows the booking at once", () => {
    const [s] = withBooking([shift("a", at(5, 12))], "a", true);
    expect(s).toMatchObject({ status: "booked", seats_left: 0 });
    expect(withBooking([s!], "a", false)[0]).toMatchObject({ status: "open", seats_left: 1 });
  });

  it("has words for every reason", () => {
    expect(payReason("rain")).toBe("rain");
    expect(payReason("traffic")).toBe("demand");
    expect(payReason(undefined)).toBe("demand");
  });
});
