import { describe, expect, it } from "vitest";

import { breakdown, invoiceFile, statusOf } from "./payouts";

const base = {
  orders: 2, food_paise: 104000, commission_paise: 20800, commission_gst_paise: 3744, ads_paise: 0, ads_gst_paise: 0, adjustments_paise: 0,
  net_paise: 79456, tds_paise: 104, tcs_paise: 0, pay_paise: 79352, next_run_on: "2026-12-28", has_pan: true,
};

describe("payouts", () => {
  it("lists only the lines that apply, ending with what reaches the bank", () => {
    const rows = breakdown(base);
    expect(rows.map((r) => r.key)).toEqual(["rest.pay.food", "rest.pay.commission", "rest.pay.commissionGst", "rest.pay.tds", "rest.pay.pay"]);
    expect(rows.reduce((s, r) => (r.strong ? s : s + r.paise), 0)).toBe(base.pay_paise);
    expect(breakdown({ ...base, adjustments_paise: -5400 }).some((r) => r.key === "rest.pay.adjust")).toBe(true);
  });
  it("names files and statuses", () => {
    expect(invoiceFile("CI/2627/000001")).toBe("invoice-CI-2627-000001.pdf");
    expect(statusOf("paid").key).toBe("rest.pay.status.paid");
    expect(statusOf("failed").cls).toContain("warn");
  });
});
