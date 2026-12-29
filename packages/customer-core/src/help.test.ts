import { describe, expect, it } from "vitest";

import { canRefundToSource, missingStep, pickedLines, pickedValue, setPick, ticketState } from "./help";

const photoIssues = ["wrong_items", "damaged", "quality"] as const;

describe("complaint form", () => {
  it("keeps picks within what was ordered", () => {
    let p = setPick({}, 2, 5, 1);
    expect(p).toEqual({ 2: 1 });
    p = setPick(p, 1, 2, 3);
    expect(pickedLines(p)).toEqual([
      { line_no: 1, quantity: 2 },
      { line_no: 2, quantity: 1 },
    ]);
    expect(setPick(p, 2, 0, 1)).toEqual({ 1: 2 });
  });

  it("adds up the reported dishes", () => {
    const items = [
      { line_no: 1, unit_price_paise: 34000 },
      { line_no: 2, unit_price_paise: 26000 },
    ];
    expect(pickedValue({ items } as never, { 1: 2, 2: 1 })).toBe(94000);
  });

  it("says what's still needed", () => {
    expect(missingStep("missing_items", {}, 0, "", [...photoIssues])).toBe("help.needItems");
    expect(missingStep("missing_items", { 1: 1 }, 0, "", [...photoIssues])).toBeNull();
    expect(missingStep("damaged", { 1: 1 }, 0, "", [...photoIssues])).toBe("help.needPhoto");
    expect(missingStep("other", {}, 0, "  ", [...photoIssues])).toBe("help.needNote");
    expect(missingStep("not_delivered", {}, 0, "", [...photoIssues])).toBeNull();
  });

  it("names the complaint's state", () => {
    expect(ticketState({ status: "open", refund_paise: 0 }).tone).toBe("wait");
    expect(ticketState({ status: "resolved", refund_paise: 100 }).key).toBe("help.state.refunded");
    expect(ticketState({ status: "rejected", refund_paise: 0 }).key).toBe("help.state.rejected");
  });

  it("offers the original payment only for online orders", () => {
    expect(canRefundToSource({ payment_method: "online", payment_status: "paid" })).toBe(true);
    expect(canRefundToSource({ payment_method: "cod", payment_status: "paid" })).toBe(false);
  });
});
