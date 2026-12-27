import type { Address } from "@fd/api-client";
import { describe, expect, it, vi } from "vitest";

vi.mock("./session", () => ({ api: {} }));
vi.mock("./location", () => ({ useDeliverySpot: () => ({}) }));

const { pickAddress, removeAddress } = await import("./addresses");

const a = (id: string, is_default = false): Address => ({
  id, is_default, label: "home", label_note: "", house: "1", area: "Park Street", landmark: "", lat: 22.5, lng: 88.3, text: id,
});

describe("pickAddress", () => {
  it("prefers the chosen one, then the default, then the first", () => {
    const list = [a("d", true), a("x"), a("y")];
    expect(pickAddress(list, "y")?.id).toBe("y");
    expect(pickAddress(list, "gone")?.id).toBe("d");
    expect(pickAddress([a("x"), a("y")], null)?.id).toBe("x");
    expect(pickAddress([], null)).toBeUndefined();
  });
});

describe("removeAddress", () => {
  it("moves the default to the newest remaining address", () => {
    const out = removeAddress([a("d", true), a("new"), a("old")], "d");
    expect(out.map((x) => [x.id, x.is_default])).toEqual([["new", true], ["old", false]]);
  });
  it("leaves the default alone when another is removed", () => {
    expect(removeAddress([a("d", true), a("x")], "x").map((x) => x.is_default)).toEqual([true]);
  });
});
