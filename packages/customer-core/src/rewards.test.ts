import type { GiftCard } from "@fd/api-client";
import { createTranslator } from "@fd/i18n";
import { describe, expect, it } from "vitest";

import { friendKey, giftAmount, giftCode, giftText, spacedCode } from "./rewards";

describe("gift cards", () => {
  it("accepts whole rupees from 100 to 10,000", () => {
    expect(giftAmount("1,500")).toBe(150000);
    expect(giftAmount("₹ 10,000")).toBe(1000000);
    for (const bad of ["", "99", "10001", "12.5", "-500", "abc"]) expect(giftAmount(bad)).toBeNull();
  });
  it("finds the code in a link or with spaces", () => {
    expect(giftCode("https://x.in/gift#ACDEFGHJKMNPQRTU")).toBe("ACDEFGHJKMNPQRTU");
    expect(giftCode(" acde fghj-kmnp qrtu ")).toBe("ACDEFGHJKMNPQRTU");
    expect(giftCode("ACDE")).toBeNull();
    expect(spacedCode("ACDEFGHJKMNPQRTU")).toBe("ACDE FGHJ KMNP QRTU");
  });
  it("writes the message with or without a name", () => {
    const t = createTranslator("en");
    const card = { amount_paise: 50000, url: "https://x.in/gift#A", to_name: "Mitali" } as GiftCard;
    expect(giftText(t, "en", card)).toBe("Mitali, here is a ₹500 gift card for food delivery: https://x.in/gift#A");
    expect(giftText(t, "en", { ...card, to_name: "" })).toBe("Here is a ₹500 gift card for food delivery: https://x.in/gift#A");
  });
});

it("says when a friend came after the monthly limit", () => {
  expect(friendKey({ joined_at: "", status: "rewarded", reward_paise: 0 })).toBe("invite.overLimit");
  expect(friendKey({ joined_at: "", status: "waiting", reward_paise: 0 })).toBe("invite.status.waiting");
});
