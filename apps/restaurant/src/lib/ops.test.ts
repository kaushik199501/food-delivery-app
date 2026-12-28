import type { Order, OpsStatus } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { acceptLeft } from "./board";
import { opsBanner } from "./ops";
import { barHeights, hourLabel, peakHours, percent } from "./sales";

const st = (p: Partial<OpsStatus>): OpsStatus => ({ accept_minutes: 8, misses: 0, alert_after: 2, pause_after: 3, window_hours: 24, paused_by_ops: false, ...p });

describe("restaurant operations", () => {
  it("counts down to the auto-reject", () => {
    const now = Date.parse("2026-12-28T12:00:00Z");
    const o = { status: "placed", placed_at: "2026-12-28T11:55:30Z" } as Order;
    expect(acceptLeft(o, now, 8)).toBe(4);
    expect(acceptLeft(o, now + 10 * 60_000, 8)).toBe(0);
    expect(acceptLeft(o, now, 0)).toBeNull();
    expect(acceptLeft({ ...o, status: "accepted" } as Order, now, 8)).toBeNull();
  });

  it("warns before pausing, and explains a pause", () => {
    expect(opsBanner(st({ misses: 1 }), true)).toBeNull();
    expect(opsBanner(st({ misses: 2 }), true)).toEqual({ kind: "warn", misses: 2, pauseAfter: 3 });
    expect(opsBanner(st({ misses: 3, paused_by_ops: true }), false)).toEqual({ kind: "paused", misses: 3 });
    // Back on after a pause: no banner until ops' window clears.
    expect(opsBanner(st({ misses: 3, paused_by_ops: true }), true)).toBeNull();
    expect(opsBanner(st({ misses: 5, pause_after: 0 }), true)).toEqual({ kind: "warn", misses: 5, pauseAfter: 0 });
  });

  it("scales charts and finds the rush", () => {
    expect(barHeights([0, 50, 100])).toEqual([0, 50, 100]);
    expect(barHeights([0, 0])).toEqual([0, 0]);
    const hours = Array(24).fill(0);
    hours[13] = 9;
    hours[20] = 12;
    hours[21] = 9;
    expect(peakHours(hours)).toEqual([20, 13, 21]);
    expect(hourLabel("en", 13)).toMatch(/1\s?pm/i);
    expect(percent(0.3333)).toBe(33);
  });
});
