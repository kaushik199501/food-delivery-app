import { describe, expect, it } from "vitest";

import { hoursOf, shiftBody, shiftHours, shiftState } from "./shifts";

const form = { zoneId: "", date: "2027-01-05", start: "18:00", end: "22:00", days: "1", seats: "10", bonus: "50" };

describe("shifts", () => {
  it("builds the request", () => {
    expect(shiftBody(form)).toEqual({ zone_id: null, date: "2027-01-05", start: "18:00", end: "22:00", days: 1, seats: 10, bonus_paise: 5000 });
    expect(shiftBody({ ...form, bonus: "" })).toMatchObject({ bonus_paise: 0 });
  });
  it("says what to fix", () => {
    expect(shiftBody({ ...form, end: "18:30" })).toMatch(/1 to 12 hours/);
    expect(shiftBody({ ...form, seats: "0" })).toMatch(/Riders needed/);
    expect(shiftBody({ ...form, days: "15" })).toMatch(/14 days/);
    expect(shiftBody({ ...form, bonus: "3000" })).toMatch(/bonus/);
  });
  it("counts hours past midnight", () => {
    expect(hoursOf("21:00", "01:00")).toBe(4);
  });
  it("knows where a shift stands", () => {
    const s = { starts_at: "2027-01-05T12:30:00Z", ends_at: "2027-01-05T16:30:00Z" };
    expect(shiftState(s, Date.parse("2027-01-05T10:00:00Z"))).toBe("upcoming");
    expect(shiftState(s, Date.parse("2027-01-05T13:00:00Z"))).toBe("running");
    expect(shiftState(s, Date.parse("2027-01-05T17:00:00Z"))).toBe("over");
    expect(shiftState({ ...s, cancelled_at: "2027-01-04T10:00:00Z" }, 0)).toBe("cancelled");
    expect(shiftHours(s)).toBe("6:00 pm to 10:00 pm");
  });
});
