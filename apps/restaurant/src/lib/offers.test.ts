import type { OfferLimits, OwnOffer } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { addDays, check, dayInKolkata, example, forGoal, offerStatus, toNewOffer } from "./offers";

const limits: OfferLimits = { enabled: true, max_percent: 60, max_off_paise: 30000, max_live: 5, max_days: 60 };
const now = new Date("2027-01-10T20:00:00Z"); // already the 11th in Kolkata

describe("offers", () => {
  it("uses Kolkata days", () => {
    expect(dayInKolkata(now)).toBe("2027-01-11");
    expect(addDays("2027-01-31", 1)).toBe("2027-02-01");
  });

  it("starts every goal from an offer that passes, whatever the limits", () => {
    for (const l of [limits, { ...limits, max_percent: 5, max_off_paise: 1000, max_days: 1 }])
      for (const g of ["new", "big", "more"] as const) expect(check(forGoal(g, l, now), "Some offer", l, now)).toEqual({});
  });

  it("finds each problem", () => {
    const f = { ...forGoal("more", limits, now), amount: "90", cap: "", each: "0", ends: "2027-01-10", code: "no!" };
    expect(Object.keys(check(f, "x", limits, now)).sort()).toEqual(["amount", "cap", "code", "each", "ends", "title"]);
    expect(check({ ...f, kind: "flat", amount: "100", min: "50" }, "Offer", limits, now).min).toBeDefined();
  });

  it("sends paise, basis points and the end of the last day", () => {
    const o = toNewOffer({ ...forGoal("more", limits, now), starts: "2027-01-12", ends: "2027-01-20" }, " Offer ", now);
    expect(o).toMatchObject({ value: 2000, max_discount_paise: 8000, title: "Offer", starts_at: "2027-01-11T18:30:00.000Z", ends_at: "2027-01-20T18:29:59.000Z" });
    expect(toNewOffer(forGoal("new", limits, now), "Offer", now)).toMatchObject({ starts_at: null, new_here_only: true, per_user_limit: 1 });
  });

  it("shows what a customer saves", () => {
    expect(example(forGoal("more", limits, now))).toEqual({ order: 50000, saving: 8000 });
    expect(example(forGoal("big", limits, now))).toEqual({ order: 60000, saving: 10000 });
  });

  it("names the state", () => {
    const o = { is_active: true, stopped: false, uses: 0, total_limit: null, starts_at: null, ends_at: "2027-02-01T00:00:00Z" } as OwnOffer;
    expect(offerStatus(o, now)).toBe("live");
    expect(offerStatus({ ...o, is_active: false }, now)).toBe("paused");
    expect(offerStatus({ ...o, is_active: false, stopped: true }, now)).toBe("stopped");
    expect(offerStatus({ ...o, ends_at: "2027-01-01T00:00:00Z" }, now)).toBe("ended");
    expect(offerStatus({ ...o, total_limit: 2, uses: 2 }, now)).toBe("used_up");
  });
});
