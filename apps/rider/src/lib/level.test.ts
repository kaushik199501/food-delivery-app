import { describe, expect, it } from "vitest";

import { aimFor, goalRows, mayDrop } from "./level";

const silver = { trips: 60, rating: 4.4, acceptance_pct: 60, completion_pct: 95, early_days: 1, bonus_pct: 10 };

describe("rider level", () => {
  it("aims for the next level", () => {
    expect([aimFor("bronze"), aimFor("silver"), aimFor("gold")]).toEqual(["silver", "gold", "gold"]);
  });
  it("compares each number with its target", () => {
    const rows = goalRows({ trips: 59, rating: 4.4, completion_pct: 90 }, silver);
    expect(rows.map((r) => r.met)).toEqual([false, true, true, false]);
    expect(rows[2]?.value).toBeUndefined();
  });
  it("warns only when the level would go down", () => {
    expect(mayDrop({ level: "gold", heading: "silver" })).toBe(true);
    expect(mayDrop({ level: "silver", heading: "silver" })).toBe(false);
    expect(mayDrop({ level: "bronze", heading: "gold" })).toBe(false);
  });
});
