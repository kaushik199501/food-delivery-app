import { describe, expect, it } from "vitest";

import { decisionProblem, deskState, previewCharge } from "./support";

describe("support desk", () => {
  it("charges the restaurant only for its own faults, capped at the food", () => {
    expect(previewCharge(50000, 40000, "restaurant", 100)).toBe(40000);
    expect(previewCharge(30000, 40000, "restaurant", 50)).toBe(15000);
    expect(previewCharge(30000, 40000, "rider", 100)).toBe(0);
  });

  it("checks the decision form", () => {
    expect(decisionProblem({ rupees: "", note: "x" }, 1000)).toMatch(/amount/);
    expect(decisionProblem({ rupees: "20", note: "x" }, 1000)).toMatch(
      /more than/,
    );
    expect(decisionProblem({ rupees: "5", note: " " }, 1000)).toMatch(/note/);
    expect(decisionProblem({ rupees: "0", note: "Sorry" }, 1000)).toBeNull();
  });

  it("names each state", () => {
    expect(
      deskState({ status: "resolved", restaurant_status: "disputed" }).label,
    ).toBe("restaurant disputes");
    expect(deskState({ status: "open", restaurant_status: "none" }).label).toBe(
      "needs a decision",
    );
    expect(
      deskState({ status: "resolved", restaurant_status: "waived" }).label,
    ).toBe("charge waived");
  });
});
