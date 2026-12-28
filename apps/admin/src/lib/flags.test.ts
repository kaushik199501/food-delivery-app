import { describe, expect, it } from "vitest";

import { audience, KEY_RULE, toKey } from "./flags";

describe("flags", () => {
  it("makes keys", () => {
    expect(toKey("New checkout!")).toBe("new_checkout");
    expect(toKey("  2 Tips ")).toBe("tips");
    expect(KEY_RULE.test(toKey("Rider beta v2"))).toBe(true);
  });
  it("says who a flag reaches", () => {
    const zone = () => "Park Street";
    expect(audience({ enabled: false, zones: [], groups: [], percent: 100 }, zone)).toBe("Off for everyone");
    expect(audience({ enabled: true, zones: [], groups: [], percent: 100 }, zone)).toBe("On for everyone");
    expect(audience({ enabled: true, zones: ["z"], groups: ["customer", "rider"], percent: 20 }, zone)).toBe(
      "On for customers, riders in Park Street (20% of them)",
    );
  });
});
