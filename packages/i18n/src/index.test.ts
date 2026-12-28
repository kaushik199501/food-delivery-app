import { describe, expect, it } from "vitest";

import bn from "./locales/bn.json";
import en from "./locales/en.json";
import hi from "./locales/hi.json";
import { formatDistance, formatMoney, formatOpensAt, pickLocale, translate } from "./index";

const placeholders = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();

describe("locale files", () => {
  for (const [name, catalog] of Object.entries({ bn, hi }) as [string, Record<string, string>][]) {
    it(`${name} has exactly the English keys`, () => {
      expect(Object.keys(catalog).sort()).toEqual(Object.keys(en).sort());
    });
    it(`${name} keeps every placeholder`, () => {
      for (const [key, value] of Object.entries(en)) {
        expect(placeholders(catalog[key] ?? ""), key).toEqual(placeholders(value));
      }
    });
  }
});

describe("translate", () => {
  it("fills placeholders with locale digits", () => {
    expect(translate("en", "home.restaurantsNearby", { count: 12 })).toBe("12 restaurants near you");
    expect(translate("bn", "home.restaurantsNearby", { count: 12 })).toBe("আপনার কাছে ১২টি রেস্তোরাঁ");
  });
  it("leaves unknown placeholders alone", () => {
    expect(translate("en", "auth.otp.title")).toBe("Enter the code sent to {phone}");
  });
});

describe("formatting", () => {
  it("formats paise as rupees with Indian grouping", () => {
    expect(formatMoney("en", 38000)).toBe("₹380");
    expect(formatMoney("en", 12550)).toBe("₹125.50");
    expect(formatMoney("en", 12345600)).toBe("₹1,23,456");
    expect(() => formatMoney("en", 10.5)).toThrow();
  });
  it("formats distance", () => {
    expect(formatDistance("en", 843)).toBe("840 m");
    expect(formatDistance("en", 2436)).toBe("2.4 km");
  });
  it("picks a locale from device preferences", () => {
    expect(pickLocale(["bn-IN", "en-GB"])).toBe("bn");
    expect(pickLocale(["fr-FR"])).toBe("en");
  });
});

describe("formatOpensAt", () => {
  // 2027-01-04 08:00 IST (Monday)
  const now = new Date("2027-01-04T02:30:00Z");
  it("says today, tomorrow or the day, in Kolkata time", () => {
    expect(formatOpensAt("en", "2027-01-04T05:30:00Z", now)).toMatch(/^Opens at 11:00\s?am$/i);
    expect(formatOpensAt("en", "2027-01-05T13:30:00Z", now)).toMatch(/^Opens tomorrow at 7:00\s?pm$/i);
    expect(formatOpensAt("en", "2027-01-08T12:30:00Z", now)).toMatch(/^Opens Friday at 6:00\s?pm$/i);
  });
});
