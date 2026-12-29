import { describe, expect, it } from "vitest";

import { inviteLink, setRole } from "./team";

describe("team", () => {
  it("keeps the invite token out of requests", () => {
    const u = new URL(inviteLink("https://partner.example", "abc_-1"));
    expect([u.pathname, u.search, u.hash]).toEqual(["/invite", "", "#abc_-1"]);
  });

  it("changes one outlet at a time", () => {
    const roles = setRole([{ restaurant_id: "a", role: "restaurant_staff" }], "b", "restaurant_manager");
    expect(roles).toHaveLength(2);
    expect(setRole(roles, "a", "restaurant_manager")).toEqual([
      { restaurant_id: "b", role: "restaurant_manager" },
      { restaurant_id: "a", role: "restaurant_manager" },
    ]);
    expect(setRole([{ restaurant_id: "a", role: "restaurant_staff" }], "a", "")).toEqual([]);
  });
});
