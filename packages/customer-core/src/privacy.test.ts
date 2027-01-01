import { describe, expect, it, vi } from "vitest";

import { collectMyData, consentLines, deleteProblem } from "./privacy";

describe("privacy", () => {
  it("joins every service's part of my data", async () => {
    const ok = (data: unknown) => vi.fn().mockResolvedValue({ data });
    const api = { identity: { GET: ok({ profile: {} }) }, orders: { GET: ok({ orders: [] }) }, notify: { GET: ok({ devices: [] }) }, catalog: { GET: ok({ favourites: [] }) } };
    const d = await collectMyData(api as never, new Date("2027-01-01T00:00:00Z"));
    expect(d).toEqual({ downloaded_at: "2027-01-01T00:00:00.000Z", account: { profile: {} }, orders: { orders: [] }, notifications: { devices: [] }, saved: { favourites: [] } });
    api.orders.GET = vi.fn().mockResolvedValue({ error: {} });
    await expect(collectMyData(api as never)).rejects.toThrow();
  });
  it("words consent and refusals", () => {
    expect(consentLines([{ purpose: "terms", granted: true, version: "2027-01", source: "customer", at: "x" }])[0]!.key).toBe("privacy.consentGiven");
    expect(deleteProblem("wallet_balance")).toBe("privacy.deleteWallet");
    expect(deleteProblem("boom")).toBe("common.error");
  });
});
