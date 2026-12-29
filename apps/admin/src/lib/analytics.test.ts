import type { AnalyticsDay } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { analyticsCsv, before, byDay, byZone, change, cohortCsv, cohortRows, csv, inZone, lost, minutes, onTime, rangeProblem, topReasons, total } from "./analytics";

const row = (day: string, zone_id: string | undefined, p: Partial<AnalyticsDay> = {}): AnalyticsDay => ({
  day,
  zone_id,
  orders: 10,
  delivered: 8,
  rejected: 1,
  cancelled: 1,
  sales_paise: 100050,
  timed: 4,
  delivery_seconds: 7200,
  late: 1,
  ...p,
});
const rows = [row("2026-12-30", "a"), row("2027-01-01", "a", { orders: 1 }), row("2027-01-01", undefined, { orders: 30 })];

describe("analytics", () => {
  it("fills quiet days, across a new year", () => {
    expect(byDay(rows, "2026-12-30", "2027-01-01").map((d) => [d.day, d.t.orders])).toEqual([
      ["2026-12-30", 10],
      ["2026-12-31", 0],
      ["2027-01-01", 31],
    ]);
    expect(before("2026-12-30", "2027-01-01")).toEqual({ from: "2026-12-27", to: "2026-12-29" });
  });
  it("groups and filters by zone", () => {
    expect(byZone(rows).map((z) => [z.zone, z.t.orders])).toEqual([
      [undefined, 30],
      ["a", 11],
    ]);
    expect(inZone(rows, "none")).toHaveLength(1);
    expect(inZone(rows, "a")).toHaveLength(2);
    expect(inZone(rows, "")).toHaveLength(3);
  });
  it("averages over the orders, not over the days", () => {
    const t = total([row("2026-12-30", "a"), row("2026-12-31", "a", { timed: 1, delivery_seconds: 3600, late: 0 })]);
    expect(minutes(t)).toBe(36);
    expect(onTime(t)).toBe(0.8);
    expect(lost(t)).toBe(0.2);
    expect(minutes(total([]))).toBeNull();
  });
  it("says how a figure moved", () => {
    expect(change(112, 100, 30, "percent")).toBe("12% more than the 30 days before");
    expect(change(30, 34.2, 7, "minutes")).toBe("4 min faster than the 7 days before");
    expect(change(0.06, 0.05, 7, "points")).toBe("1 point more than the 7 days before");
    expect(change(5, 5, 1, "percent")).toBe("Same as the day before");
    expect(change(5, 0, 7, "percent")).toBeNull();
    expect(change(null, 3, 7, "minutes")).toBeNull();
  });
  it("checks a range", () => {
    expect(rangeProblem("2026-01-01", "2026-12-31", "2026-12-31")).toBeNull();
    expect(rangeProblem("2026-01-02", "2026-01-01", "2026-12-31")).toMatch(/after/);
    expect(rangeProblem("2026-12-30", "2027-01-01", "2026-12-31")).toMatch(/future/);
    expect(rangeProblem("2025-12-01", "2026-12-31", "2026-12-31")).toMatch(/366/);
    expect(rangeProblem("", "2026-12-31", "2026-12-31")).toMatch(/both/);
  });
  it("adds up reasons from several zones", () => {
    const got = topReasons([
      { zone_id: "a", status: "rejected", reason: "too_busy", orders: 2 },
      { zone_id: "b", status: "rejected", reason: "too_busy", orders: 3 },
      { zone_id: "a", status: "cancelled", reason: "Ordered twice", orders: 4 },
    ]);
    expect(got).toEqual([
      { status: "rejected", label: "Kitchen too busy", orders: 5 },
      { status: "cancelled", label: "Ordered twice", orders: 4 },
    ]);
  });
  it("shows the share of a group that came back", () => {
    expect(
      cohortRows([
        { start: "2026-11-30", active: [0, 0, 0, 0] },
        { start: "2026-12-07", active: [4, 1, 0] },
        { start: "2026-12-14", active: [0, 0] },
      ]),
    ).toEqual([
      { start: "2026-12-07", size: 4, back: [0.25, 0] },
      { start: "2026-12-14", size: 0, back: [0] },
    ]);
    expect(cohortCsv([{ start: "2026-12-07", active: [4, 1, 0] }], "week")).toBe(
      "First order in the week of,New customers,Ordered 1 week later,Ordered 2 weeks later\r\n2026-12-07,4,1,0\r\n",
    );
  });
  it("writes a CSV that a spreadsheet can't be tricked by", () => {
    expect(csv(["A"], [['=HYPERLINK("x")'], ["a,b"], [-5], [null]])).toBe(`A\r\n"'=HYPERLINK(""x"")"\r\n"a,b"\r\n-5\r\n\r\n`);
    expect(analyticsCsv([row("2026-12-30", "a", { timed: 0, delivery_seconds: 0 })], () => "Salt Lake").split("\r\n")[1]).toBe("2026-12-30,Salt Lake,10,8,1,1,1000.5,0,,1");
  });
});
