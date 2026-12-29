import { translate } from "@fd/i18n";
import type { MessageKey, Vars } from "@fd/i18n/format";
import { describe, expect, it } from "vitest";

import { directionsUrl, giftProblems, hasRider, slotDays, slotText, statusKey, stepsOf, toReceiver } from "./orderKinds";

const t = (k: MessageKey, v?: Vars) => translate("en", k, v);
const now = new Date("2027-01-03T18:00:00+05:30"); // a Sunday
const slot = (s: string) => ({ start: new Date(s).toISOString(), end: "" });
const plain = (s: string) => s.replace(/[\u202f\u00a0]/g, " ").toLowerCase();

describe("order kinds", () => {
  it("names days in Kolkata time", () => {
    // 18:45 UTC is already Monday in Kolkata.
    const days = slotDays(t, "en", [slot("2027-01-03T23:30:00+05:30"), slot("2027-01-04T00:15:00+05:30"), slot("2027-01-05T12:00:00+05:30")], now);
    expect(days.map((d) => d.name)).toEqual(["Today", "Tomorrow", "Tuesday"]);
    expect(plain(days[2]!.slots[0]!.label)).toBe("12:00 pm – 12:30 pm");
    expect(plain(slotText(t, "en", "2027-01-03T19:00:00+05:30", now))).toBe("today, 7:00 pm to 7:30 pm");
  });
  it("shows the steps an order really goes through", () => {
    expect(stepsOf({ fulfilment: "pickup" })).toEqual(["placed", "accepted", "ready", "delivered"]);
    expect(stepsOf({ fulfilment: "delivery", scheduled_for: "x" })[0]).toBe("scheduled");
    expect(stepsOf({ fulfilment: "restaurant", scheduled_for: "x", party_id: "p" })).toEqual(["accepted", "ready", "delivered"]);
    expect(statusKey("delivered", "pickup")).toBe("order.collected");
    expect(statusKey("delivered", "delivery")).toBe("order.delivered");
    expect(hasRider({ status: "accepted", fulfilment: "pickup" })).toBe(false);
  });
  it("checks the receiver", () => {
    expect(giftProblems({ name: " ", phone: "123", message: "", hideBill: false })).toEqual({ name: "gift.nameNeeded", phone: "gift.phoneNeeded" });
    const g = { name: " Mitali ", phone: "+91 98300 11223", message: " Hi ", hideBill: true };
    expect(giftProblems(g)).toEqual({});
    expect(toReceiver(g)).toEqual({ name: "Mitali", phone: "9830011223", message: "Hi", hide_bill: true });
  });
  it("links to directions", () => {
    expect(directionsUrl(22.5, 88.3)).toContain("destination=22.5,88.3");
  });
});
