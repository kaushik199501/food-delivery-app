import type { Party } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { blankLine, groupParties, priceLines, quoteTotal, toPaise, toQuote } from "./party";

const asked = [{ item_id: "i1", name: "Biryani", options: "Full", quantity: 40, unit_price_paise: 25000, is_veg: false }];

describe("party prices", () => {
  it("starts from the menu prices, then from the last price sent", () => {
    expect(priceLines({ lines: asked })[0]).toMatchObject({ itemId: "i1", quantity: "40", price: "250" });
    const quote = { lines: [{ ...asked[0]!, unit_price_paise: 22050 }] } as Party["quote"];
    expect(priceLines({ lines: asked, quote })[0]!.price).toBe("220.5");
    expect(priceLines({ lines: [] })).toHaveLength(1); // only described in a note: one empty line to fill in
  });

  it("reads money without floating point slips", () => {
    expect(toPaise("₹1,234.50")).toBe(123450);
    expect(toPaise("19.99")).toBe(1999);
    for (const bad of ["", "abc", "-5", "1.234", "1e3"]) expect(toPaise(bad)).toBeNull();
  });

  it("refuses a line that isn't filled in", () => {
    expect(toQuote([...priceLines({ lines: asked }), blankLine(1)])).toBeNull();
    expect(toQuote([{ ...blankLine(1), name: "Delivery", price: "300" }])).toEqual([{ name: "Delivery", options: "", quantity: 1, unit_price_paise: 30000, is_veg: true }]);
    expect(toQuote([{ ...blankLine(1), name: "x", price: "0" }])).toBeNull();
    expect(quoteTotal(priceLines({ lines: asked }))).toBe(1000000);
  });

  it("puts the most urgent answer first", () => {
    const p = (id: string, status: string, reply_by: string) => ({ id, status, reply_by }) as Party;
    const g = groupParties([p("a", "requested", "2027-01-02"), p("b", "requested", "2027-01-01"), p("c", "paid", ""), p("d", "quoted", "")]);
    expect(g.toAnswer.map((x) => x.id)).toEqual(["b", "a"]);
    expect([g.quoted.length, g.booked.length]).toEqual([1, 1]);
  });
});
