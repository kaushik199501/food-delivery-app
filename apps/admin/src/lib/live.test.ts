import type { LiveMap } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { canReassign, minutesSince, summarize } from "./live";

const job = (p: Partial<LiveMap["jobs"][number]>) =>
  ({ order_id: "o", code: "A", status: "searching", picked_up: false, restaurant_id: "r", pickup_lat: 0, pickup_lng: 0, drop_lat: 0, drop_lng: 0, shared: false, round: 1, created_at: "2027-01-01T10:00:00Z", ...p }) as LiveMap["jobs"][number];

describe("live map", () => {
  it("splits riders and trips", () => {
    const s = summarize({
      at: "",
      riders: [
        { rider_id: "1", name: "Bapi", vehicle: "bike", lat: 0, lng: 0 },
        { rider_id: "2", name: "Amit", vehicle: "bike", lat: 0, lng: 0, busy_order_id: "o" },
      ],
      jobs: [job({ code: "B", created_at: "2027-01-01T10:05:00Z" }), job({ code: "A" }), job({ code: "C", status: "assigned", rider_id: "2" })],
    });
    expect(s.free.map((r) => r.name)).toEqual(["Bapi"]);
    expect(s.busy.map((r) => r.name)).toEqual(["Amit"]);
    expect(s.searching.map((j) => j.code)).toEqual(["A", "B"]);
    expect(s.onTrip.map((j) => j.code)).toEqual(["C"]);
  });
  it("only moves trips before pickup", () => {
    expect(canReassign(job({ status: "assigned" }))).toBe(true);
    expect(canReassign(job({ status: "assigned", picked_up: true }))).toBe(false);
    expect(canReassign(job({}))).toBe(false);
    expect(minutesSince("2027-01-01T10:00:00Z", Date.parse("2027-01-01T10:06:30Z"))).toBe(6);
  });
});
