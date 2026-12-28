import { describe, expect, it } from "vitest";

import { ago, depositPaise, incentiveBody, kolkataToday } from "./riders";

describe("rider helpers", () => {
  it("checks deposits against the cash held", () => {
    expect(depositPaise("1500", 210000)).toBe(150000);
    expect(depositPaise("2100.50", 210000)).toBe("That's more than the rider holds");
    expect(depositPaise("", 1000)).toBe("Type the amount handed in");
    expect(depositPaise("-5", 1000)).toBe("Type the amount handed in");
  });

  it("builds an incentive body from the form", () => {
    const ok = incentiveBody({ title: " Lunch rush ", zoneId: "", trips: "8", bonus: "150", from: "2027-01-05", to: "2027-01-05", active: true });
    expect(ok).toEqual({ title: "Lunch rush", zone_id: null, trips_target: 8, bonus_paise: 15000, starts_on: "2027-01-05", ends_on: "2027-01-05", active: true });
    expect(incentiveBody({ title: "x", zoneId: "", trips: "0", bonus: "10", from: "2027-01-05", to: "2027-01-05", active: true })).toMatch(/Trips/);
    expect(incentiveBody({ title: "x", zoneId: "", trips: "2", bonus: "10", from: "2027-01-06", to: "2027-01-05", active: true })).toMatch(/date/);
  });

  it("formats alert age and India's date", () => {
    const now = Date.parse("2027-01-05T10:00:00Z");
    expect(ago("2027-01-05T09:57:00Z", now)).toBe("3 min ago");
    expect(ago("2027-01-05T07:00:00Z", now)).toBe("3 h ago");
    expect(kolkataToday(new Date("2027-01-04T20:00:00Z"))).toBe("2027-01-05");
  });
});
