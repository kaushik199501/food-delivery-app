import { describe, expect, it, vi } from "vitest";

vi.mock("@/lib/session", () => ({ api: {} }));

import { isOn } from "./flags";

describe("flags", () => {
  it("falls back until loaded, then missing is off", () => {
    expect(isOn(undefined, "tips", true)).toBe(true);
    expect(isOn({ tips: false }, "tips", true)).toBe(false);
    expect(isOn({}, "tips", true)).toBe(false);
    expect(isOn({ tips: true }, "tips", false)).toBe(true);
  });
});
