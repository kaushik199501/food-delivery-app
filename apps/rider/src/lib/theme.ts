import type { Locale } from "@fd/i18n";

// One accent colour, high-contrast text, generous spacing: easy to read in
// sunlight and easy to hit with a thumb.
export const colors = {
  brand: "#0F7B5F",
  brandDark: "#0A5A45",
  text: "#1C1C1C",
  textMuted: "#5C5C5C",
  border: "#E0E0E0",
  background: "#FFFFFF",
  surface: "#F7F7F7",
  veg: "#1B873F",
  nonVeg: "#C0392B",
  error: "#B00020",
  success: "#1B873F",
};

export const space = { xs: 4, sm: 8, md: 16, lg: 24, xl: 32 };
export const radius = { sm: 8, md: 12, lg: 16 };
/** Minimum touch target (Android guideline is 48dp). */
export const touch = 52;

export const fontSize = { sm: 14, md: 16, lg: 20, xl: 26 };

/** Bundled font family per script, so Bengali and Hindi render with matching weight. */
export function fontFamily(locale: Locale, weight: "regular" | "semibold" = "regular"): string {
  const w = weight === "regular" ? "400Regular" : "600SemiBold";
  if (locale === "bn") return `NotoSansBengali_${w}`;
  if (locale === "hi") return `NotoSansDevanagari_${w}`;
  return `NotoSans_${w}`;
}
