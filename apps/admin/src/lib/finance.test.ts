import { describe, expect, it } from "vitest";

import { bpsToPercent, istDate, lastWeek, mondayOf, percentToBps, utrProblem, week, weekLabel, weekOver } from "./finance";

describe("finance helpers", () => {
  it("works out India-time weeks", () => {
    // 18:45 UTC on Sunday 27 Dec is 00:15 Monday 28 Dec in India.
    const mon = new Date("2026-12-27T18:45:00Z");
    expect(istDate(mon)).toBe("2026-12-28");
    expect(lastWeek(mon)).toBe("2026-12-21");
    expect(mondayOf("2026-12-27")).toBe("2026-12-21");
    expect(week("2026-12-23", 1)).toEqual({ start: "2026-12-28", end: "2027-01-03" });
    expect(weekOver("2026-12-21", mon)).toBe(true);
    expect(weekOver("2026-12-28", mon)).toBe(false);
    expect(weekLabel("2026-12-21")).toMatch(/21 Dec.*27 Dec 2026/);
  });
  it("converts rates and checks references", () => {
    expect(bpsToPercent(10)).toBe("0.1");
    expect(percentToBps("0.1")).toBe(10);
    expect(percentToBps("5")).toBe(500);
    expect(typeof percentToBps("50")).toBe("string");
    expect(utrProblem("abc")).not.toBeNull();
    expect(utrProblem("SBIN12345678")).toBeNull();
  });
});
