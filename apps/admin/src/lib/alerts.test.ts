import type { RestaurantAlert } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { alertText, sortAlerts } from "./alerts";

const a = (id: number, kind: "missed" | "paused", at: string): RestaurantAlert => ({
  id,
  kind,
  misses: kind === "paused" ? 3 : 2,
  restaurant_id: "r",
  restaurant_name: "Thakurbari",
  created_at: at,
});

describe("restaurant alerts", () => {
  it("says what happened", () => {
    expect(alertText({ kind: "missed", misses: 2 })).toMatch(/^2 orders weren't accepted/);
    expect(alertText({ kind: "paused", misses: 1 })).toMatch(/^Paused after 1 order /);
  });
  it("puts pauses first, newest first", () => {
    const out = sortAlerts([a(1, "missed", "2026-12-28T10:00:00Z"), a(2, "paused", "2026-12-28T09:00:00Z"), a(3, "missed", "2026-12-28T11:00:00Z")]);
    expect(out.map((x) => x.id)).toEqual([2, 3, 1]);
  });
});
