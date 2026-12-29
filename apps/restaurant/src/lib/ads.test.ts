import type { AdCampaign, AdRules } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { adStatus, checkAd, covers, fromAd, newAd, toAdInput, totals } from "./ads";

const rules: AdRules = { enabled: true, min_bid_paise: 200, max_bid_paise: 5000, min_budget_paise: 10000, max_budget_paise: 1000000, home_slots: 2, search_slots: 1 };
const now = new Date("2027-01-05T20:00:00Z"); // already the 6th in Kolkata

describe("ads", () => {
  it("starts with a form that can be sent", () => {
    const f = newAd(rules, now);
    expect(f).toMatchObject({ bid: "5", budget: "200", starts: "2027-01-06" });
    expect(checkAd(f, rules, now, false)).toEqual({});
    expect(toAdInput(f)).toEqual({ bid_paise: 500, daily_budget_paise: 20000, in_home: true, in_search: true, ends_on: "" });
  });
  it("finds what the server would refuse", () => {
    const f = newAd(rules, now);
    expect(checkAd({ ...f, bid: "1" }, rules, now, false).bid?.vars).toEqual({ min: "₹2", max: "₹50" });
    expect(checkAd({ ...f, bid: "50" }, rules, now, false).budget?.key).toBe("rest.ad.err.cover");
    expect(checkAd({ ...f, budget: "x" }, rules, now, false).budget?.key).toBe("rest.ad.err.amount");
    expect(checkAd({ ...f, home: false, search: false }, rules, now, false).where).toBeDefined();
    expect(checkAd({ ...f, starts: "2027-01-05" }, rules, now, false).starts).toBeDefined();
    expect(checkAd({ ...f, starts: "2027-01-01" }, rules, now, true)).toEqual({});
    expect(checkAd({ ...f, starts: "2027-01-01", ends: "2027-01-05" }, rules, now, true).ends).toBeDefined();
  });
  it("says what a day can cost with GST", () => {
    expect(covers({ ...newAd(rules, now), bid: "6", budget: "100" })).toEqual({ taps: 16, max: 11800 });
    expect(covers({ ...newAd(rules, now), bid: "" })).toBeUndefined();
  });
  it("tells waiting from running, and adds up days", () => {
    const a = { status: "running", starts_on: "2027-01-07", ends_on: null, bid_paise: 500, daily_budget_paise: 20000, in_home: true, in_search: false } as AdCampaign;
    expect(adStatus(a, now)).toBe("scheduled");
    expect(adStatus({ ...a, starts_on: "2027-01-06" }, now)).toBe("running");
    expect(fromAd(a).ends).toBe("");
    const d = { day: "2027-01-05", shown: 10, clicks: 2, spend_paise: 900, orders: 1, sales_paise: 40000 };
    expect(totals([d, d])).toEqual({ shown: 20, clicks: 4, spend_paise: 1800, orders: 2, sales_paise: 80000 });
  });
});
