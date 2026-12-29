import { describe, expect, it } from "vitest";

import { fromWorld, toWorld } from "./mapMath";

describe("map maths", () => {
  it("round-trips a Kolkata point", () => {
    const w = toWorld(22.5535, 88.352, 17);
    const back = fromWorld(w.x, w.y, 17);
    expect(back.lat).toBeCloseTo(22.5535, 6);
    expect(back.lng).toBeCloseTo(88.352, 6);
  });
  it("puts 0,0 in the middle of the world", () => {
    const w = toWorld(0, 0, 1);
    expect(w.x).toBeCloseTo(256);
    expect(w.y).toBeCloseTo(256);
  });
  it("matches the OSM tile for Park Street at zoom 17", () => {
    const w = toWorld(22.5535, 88.352, 17);
    expect([Math.floor(w.x / 256), Math.floor(w.y / 256)]).toEqual([97703, 57103]);
  });
});
