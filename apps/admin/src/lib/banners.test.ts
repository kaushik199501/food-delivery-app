import type { AdminBanner } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { bannerStatus, fromBanner, toInput, toLocalInput } from "./banners";

const b: AdminBanner = {
  id: "b1", title: "Biryani week", subtitle: "", image_url: "", target_kind: "cuisine", target: "biryani",
  starts_at: "2027-01-10T04:30:00Z", ends_at: null, is_active: true, live_now: false,
};

describe("banners", () => {
  it("round-trips through the form", () => {
    const f = fromBanner(b);
    expect(f.startsAt).toBe(toLocalInput("2027-01-10T04:30:00Z"));
    const input = toInput(f);
    expect(input.starts_at).toBe("2027-01-10T04:30:00.000Z");
    expect(input.ends_at).toBeNull();
  });
  it("says when a banner shows", () => {
    expect(bannerStatus(b, new Date("2027-01-01"))).toBe("scheduled");
    expect(bannerStatus({ ...b, live_now: true })).toBe("live");
    expect(bannerStatus({ ...b, is_active: false })).toBe("off");
    expect(bannerStatus({ ...b, starts_at: null, ends_at: "2026-01-01T00:00:00Z" })).toBe("ended");
  });
});
