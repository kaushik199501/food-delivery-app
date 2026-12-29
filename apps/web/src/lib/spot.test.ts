import { describe, expect, it } from "vitest";

import { parseSpot } from "./spot";

describe("parseSpot", () => {
  it("reads a saved spot", () => {
    expect(parseSpot('{"lat":22.5,"lng":88.3,"label":"Home","addressId":"a1"}')).toEqual({ lat: 22.5, lng: 88.3, label: "Home", addressId: "a1" });
  });
  it("treats anything malformed as not chosen", () => {
    for (const raw of [undefined, "", "nope", "null", "{}", '{"lat":"22","lng":88,"label":"x"}', '{"lat":220,"lng":88,"label":"x"}']) {
      expect(parseSpot(raw)).toBeNull();
    }
  });
});
