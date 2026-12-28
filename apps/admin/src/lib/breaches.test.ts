import { describe, expect, it } from "vitest";

import { fromLocal, owed, toLocal } from "./breaches";

describe("breaches", () => {
  const now = Date.parse("2027-01-10T12:00:00Z");
  it("counts down the 72 hours", () => {
    expect(owed({ detected_at: "2027-01-10T02:00:00Z", board_notified_at: null, people_notified_at: null, status: "open" }, now)).toEqual([
      "Report to the Data Protection Board: 62 h left",
      "Tell the people affected",
    ]);
    expect(owed({ detected_at: "2027-01-06T12:00:00Z", board_notified_at: null, people_notified_at: "x", status: "open" }, now)).toEqual([
      "Report to the Data Protection Board is 24 h late",
    ]);
    expect(owed({ detected_at: "2027-01-06T12:00:00Z", board_notified_at: null, people_notified_at: null, status: "closed" }, now)).toEqual([]);
  });
  it("round-trips local times", () => {
    expect(fromLocal("")).toBeNull();
    const iso = fromLocal(toLocal("2027-01-10T12:30:00Z"))!;
    expect(iso).toBe("2027-01-10T12:30:00.000Z");
  });
});
