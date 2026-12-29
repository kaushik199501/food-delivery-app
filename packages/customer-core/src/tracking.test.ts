import { describe, expect, it } from "vitest";

import { distanceM, etaMinutes, progress } from "./tracking";

const parkStreet = { lat: 22.5535, lng: 88.352 };
const esplanade = { lat: 22.5646, lng: 88.3515 };

describe("tracking helpers", () => {
  it("measures distance in metres", () => {
    const d = distanceM(parkStreet, esplanade);
    expect(d).toBeGreaterThan(1200);
    expect(d).toBeLessThan(1300);
    expect(distanceM(parkStreet, parkStreet)).toBe(0);
  });

  it("puts the rider along the way", () => {
    expect(progress(parkStreet, esplanade, parkStreet)).toBeCloseTo(0, 2);
    expect(progress(parkStreet, esplanade, esplanade)).toBe(1);
    const half = { lat: (parkStreet.lat + esplanade.lat) / 2, lng: (parkStreet.lng + esplanade.lng) / 2 };
    expect(progress(parkStreet, esplanade, half)).toBeCloseTo(0.5, 1);
    // A rider who wandered further away than the start shows 0, not a negative.
    expect(progress(parkStreet, esplanade, { lat: 22.53, lng: 88.35 })).toBe(0);
  });

  it("estimates minutes, never less than one", () => {
    expect(etaMinutes(0)).toBe(1);
    expect(etaMinutes(1250)).toBe(6);
    expect(etaMinutes(3000)).toBe(13);
  });
});
