import { describe, expect, it } from "vitest";

import { ageOn, cleanPhone, formatPhone, isValidPhone, toISODate } from "./validation";

describe("phone", () => {
  it("cleans common formats", () => {
    expect(cleanPhone("+91 98300-12345")).toBe("9830012345");
    expect(cleanPhone("09830012345")).toBe("9830012345");
    expect(cleanPhone("98300123456789")).toBe("9830012345");
  });
  it("validates Indian mobiles", () => {
    expect(isValidPhone("9830012345")).toBe(true);
    expect(isValidPhone("5830012345")).toBe(false);
    expect(isValidPhone("983001234")).toBe(false);
  });
  it("formats while typing", () => {
    expect(formatPhone("98300")).toBe("98300");
    expect(formatPhone("983001")).toBe("98300 1");
  });
});

describe("age", () => {
  const today = new Date(2026, 11, 27);
  it("counts the birthday itself", () => {
    expect(ageOn(new Date(2008, 11, 27), today)).toBe(18);
    expect(ageOn(new Date(2008, 11, 28), today)).toBe(17);
  });
  it("formats dates for the API", () => {
    expect(toISODate(new Date(1995, 7, 5))).toBe("1995-08-05");
  });
});
