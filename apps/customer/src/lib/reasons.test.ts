import { describe, expect, it } from "vitest";

import { reasonText } from "./reasons";

const t = (k: string) => `T:${k}`;

describe("reasonText", () => {
  it("translates codes and keeps typed reasons", () => {
    expect(reasonText("no_response", t)).toBe("T:order.reason.no_response");
    expect(reasonText("Restaurant flooded", t)).toBe("Restaurant flooded");
    expect(reasonText("other", t)).toBeNull();
    expect(reasonText(undefined, t)).toBeNull();
  });
});
