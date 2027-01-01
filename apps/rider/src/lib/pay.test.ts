import { describe, expect, it } from "vitest";

import { advanceChoices, amountProblem, rupeesText, toPaise } from "./pay";

describe("pay", () => {
  it("reads amounts the way riders type them", () => {
    expect(toPaise("250")).toBe(25000);
    expect(toPaise(" ₹1,250.5 ")).toBe(125050);
    expect(toPaise("0.29")).toBe(29);
    for (const bad of ["", "abc", "-5", "1.234", "1e5"]) expect(toPaise(bad)).toBeNull();
    expect(rupeesText(25060)).toBe("250.60");
    expect(rupeesText(25000)).toBe("250");
  });

  it("says why an amount can't be taken", () => {
    expect(amountProblem(null, 10000, 50000)).toBe("least");
    expect(amountProblem(9999, 10000, 50000)).toBe("least");
    expect(amountProblem(50001, 10000, 50000)).toBe("most");
    expect(amountProblem(50000, 10000, 50000)).toBeNull();
  });

  it("offers up to three advances", () => {
    expect(advanceChoices(10000, 75000)).toEqual([10000, 40000, 75000]);
    expect(advanceChoices(10000, 10000)).toEqual([10000]);
    expect(advanceChoices(10000, 15000)).toEqual([10000, 15000]);
  });
});
