import { describe, expect, it, vi } from "vitest";

vi.mock("./session", () => ({ api: {} }));
vi.mock("expo-linking", () => ({ createURL: () => "" }));
vi.mock("expo-web-browser", () => ({}));
vi.mock("./config", () => ({ config: { ordersUrl: "http://x" } }));

import { absoluteUrl, timeLeft, walletCovers } from "./payments";

describe("absoluteUrl", () => {
  it("joins paths onto the service", () => {
    expect(absoluteUrl("/v1/payments/sim/abc", "http://10.0.2.2:8083/")).toBe("http://10.0.2.2:8083/v1/payments/sim/abc");
    expect(absoluteUrl("v1/x", "http://h")).toBe("http://h/v1/x");
  });
  it("keeps full URLs", () => {
    expect(absoluteUrl("https://pay.example/x", "http://h")).toBe("https://pay.example/x");
  });
});

describe("timeLeft", () => {
  const now = Date.parse("2027-01-01T10:00:00Z");
  it("counts down", () => {
    expect(timeLeft("2027-01-01T10:14:05Z", now)).toBe("14:05");
    expect(timeLeft("2027-01-01T10:00:09Z", now)).toBe("0:09");
  });
  it("is null when over or missing", () => {
    expect(timeLeft("2027-01-01T09:59:00Z", now)).toBeNull();
    expect(timeLeft(undefined, now)).toBeNull();
  });
});

describe("walletCovers", () => {
  it("needs the full total", () => {
    expect(walletCovers(50000, 49900)).toBe(true);
    expect(walletCovers(40000, 49900)).toBe(false);
    expect(walletCovers(0, 0)).toBe(false);
  });
});
