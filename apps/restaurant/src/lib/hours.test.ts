import { describe, expect, it } from "vitest";

import { copyToAll, pastMidnight, toSlots, toWeek, weekProblem } from "./hours";

describe("hours form", () => {
  it("treats no slots as open all day and round-trips", () => {
    expect(toWeek([]).alwaysOpen).toBe(true);
    const slots = [
      { day: 1, opens: "19:00", closes: "23:00" },
      { day: 1, opens: "11:00", closes: "15:00" },
      { day: 5, opens: "18:00", closes: "02:00" },
    ];
    const w = toWeek(slots);
    expect(w.alwaysOpen).toBe(false);
    expect(w.days[1]!.ranges.map((r) => r.opens)).toEqual(["11:00", "19:00"]);
    expect(w.days[0]!.open).toBe(false);
    expect(toSlots(w)).toHaveLength(3);
  });
  it("finds problems", () => {
    const w = toWeek([{ day: 1, opens: "11:00", closes: "15:00" }]);
    expect(weekProblem(w)).toBeNull();
    w.days[1]!.ranges.push({ opens: "14:00", closes: "16:00" });
    expect(weekProblem(w)).toBe("rest.hours.errOverlap");
    const late = toWeek([{ day: 6, opens: "20:00", closes: "03:00" }, { day: 0, opens: "01:00", closes: "05:00" }]);
    expect(weekProblem(late)).toBe("rest.hours.errOverlap");
    const none = toWeek([{ day: 1, opens: "11:00", closes: "15:00" }]);
    none.days[1]!.open = false;
    expect(weekProblem(none)).toBe("rest.hours.errNone");
  });
  it("copies a day to every day", () => {
    const w = copyToAll(toWeek([{ day: 1, opens: "10:00", closes: "22:00" }]), 1);
    expect(toSlots(w)).toHaveLength(7);
    expect(pastMidnight({ opens: "18:00", closes: "01:00" })).toBe(true);
  });
});
