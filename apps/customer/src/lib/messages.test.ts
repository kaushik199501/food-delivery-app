import { describe, expect, it } from "vitest";

import { confirmSent, lastId, markFailed, maskedCallUrl, mergeMessages, type Shown } from "./messages";

const m = (id: number, body = "hi"): Shown => ({ id, sender_role: "customer", mine: true, body, at: "2027-01-05T10:00:00Z" });

describe("chat messages", () => {
  it("merges without duplicates and keeps sending ones last", () => {
    const have = [m(1), m(3), { ...m(-1), pending: true }];
    const out = mergeMessages(have, [m(3), m(2), m(4)]);
    expect(out.map((x) => x.id)).toEqual([1, 2, 3, 4, -1]);
    expect(mergeMessages(out, [m(4)])).toBe(out);
    expect(lastId(out)).toBe(4);
  });

  it("swaps a sending message for the saved one, even if the live update won", () => {
    const have = [m(1), m(5, "live copy"), { ...m(-7), pending: true }];
    const out = confirmSent(have, -7, m(5, "saved"));
    expect(out.map((x) => [x.id, x.body])).toEqual([
      [1, "hi"],
      [5, "saved"],
    ]);
  });

  it("marks failures", () => {
    expect(markFailed([{ ...m(-2), pending: true }], -2)[0]).toMatchObject({ pending: false, failed: true });
  });

  it("builds a dial link with the PIN", () => {
    expect(maskedCallUrl("+91 80 4719 0000", "4821")).toBe("tel:+918047190000,,4821%23");
  });
});
