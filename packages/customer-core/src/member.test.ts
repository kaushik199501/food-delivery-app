import { createTranslator } from "@fd/i18n";
import { describe, expect, it } from "vitest";

import { benefitLines, couponSaving } from "./member";

const none = { free_delivery: false, free_delivery_min_paise: 0, discount_bps: 0, discount_max_paise: 0, discount_min_paise: 0 };

describe("membership", () => {
  it("says what a plan gives", () => {
    const t = createTranslator("en");
    expect(benefitLines(t, "en", { ...none, free_delivery: true, discount_bps: 1000 })).toEqual(["Free delivery on every order", "10% off your food"]);
    expect(benefitLines(t, "en", { free_delivery: true, free_delivery_min_paise: 19900, discount_bps: 750, discount_max_paise: 7500, discount_min_paise: 29900 })).toEqual([
      "Free delivery on food of ₹199 or more",
      "7.5% off your food, up to ₹75, on food of ₹299 or more",
    ]);
    expect(benefitLines(t, "en", none)).toEqual([]);
  });
  it("splits the discount", () => {
    expect(couponSaving({ discount_paise: 12500, member_saving_paise: 2500 })).toBe(10000);
  });
});
