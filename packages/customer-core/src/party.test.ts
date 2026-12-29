import type { MenuCategory, Party } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { partyDays, partyDishes, partyEnd, partyNeeds, partyTimes, pickedLines, pickedPaise, wholeNumber } from "./party";

const rules = { enabled: true, deposit_percent: 25, free_cancel_hours: 48, balance_due_hours: 24, reply_hours: 24, quote_hours: 48, max_ahead_days: 30 };
const now = new Date("2026-12-29T09:10:00Z"); // 2:40 pm in Kolkata

describe("days and times", () => {
  it("gives the restaurant its notice, in Kolkata time", () => {
    const terms = { min_notice_hours: 24, rules };
    const days = partyDays("en", terms, now);
    expect(days[0]?.key).toBe("2026-12-30");
    expect(partyTimes("en", "2026-12-30", terms, now)[0]?.start).toBe("2026-12-30T09:30:00.000Z"); // 3 pm
    expect(partyTimes("en", "2026-12-29", terms, now)).toEqual([]);
    expect(partyTimes("en", "2027-01-05", terms, now)).toHaveLength(31);
    expect(days.at(-1)?.key).toBe("2027-01-28");
  });
});

describe("dishes", () => {
  const menu = [
    { name: "Biryani", items: [{ id: "b", name: "Biryani", price_paise: 20000, is_veg: false, variants: [{ id: "h", name: "Half", price_paise: 20000 }, { id: "f", name: "Full", price_paise: 34000 }] }] },
    { name: "Sweets", items: [{ id: "s", name: "Rosogolla", price_paise: 2500, is_veg: true, variants: [] }] },
  ] as unknown as MenuCategory[];
  it("has one row per size and adds up what was typed", () => {
    const groups = partyDishes(menu);
    expect(groups[0]?.dishes.map((d) => d.key)).toEqual(["b:h", "b:f"]);
    const lines = pickedLines(groups, { "b:f": "40", s: "1,00", "b:h": "0" });
    expect(lines.map((l) => l.quantity)).toEqual([40, 100]);
    expect(pickedPaise(lines)).toBe(40 * 34000 + 100 * 2500);
  });
  it("reads numbers", () => {
    expect(wholeNumber("2,000", 2000)).toBe(2000);
    expect(wholeNumber("2001", 2000)).toBeNull();
    expect(wholeNumber("4.5", 100)).toBeNull();
    expect(wholeNumber("9", 100, 10)).toBeNull();
  });
});

describe("what's missing and why it ended", () => {
  const full = { start: "x", guests: "40", brings: true, hasAddress: true, lines: 2, note: "" };
  it("names the first missing thing", () => {
    expect(partyNeeds(full)).toBeNull();
    expect(partyNeeds({ ...full, start: null })).toBe("party.need.time");
    expect(partyNeeds({ ...full, guests: "5" })).toBe("party.need.guests");
    expect(partyNeeds({ ...full, hasAddress: false })).toBe("party.need.address");
    expect(partyNeeds({ ...full, lines: 0 })).toBe("party.need.dishes");
    expect(partyNeeds({ ...full, lines: 0, note: "Kosha mangsho for all" })).toBeNull();
  });
  it("explains the end", () => {
    const p = (x: Partial<Party>) => partyEnd(x as Party);
    expect(p({ status: "expired" })).toBe("party.closed.noAnswer");
    expect(p({ status: "cancelled", closed_by: "customer" })).toBeNull();
    expect(p({ status: "declined", closed_by: "restaurant" })).toBe("party.closed.restaurant");
  });
});
