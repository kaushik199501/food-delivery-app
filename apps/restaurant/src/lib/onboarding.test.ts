import type { Application } from "@fd/api-client";
import { describe, expect, it } from "vitest";

import { checkStep, firstStep, stepOf, toForm, toInput, validGSTIN, validMobile, type Form } from "./onboarding";

const blank: Form = {
  outlet_name: "", contact_phone: "", address: "", area: "", lat: null, lng: null, cuisines: "", cost_for_two: "",
  is_pure_veg: false, fssai_number: "", pan: "", legal_name: "", gstin: "", bank_holder_name: "",
  bank_account_number: "", bank_account_confirm: "", bank_ifsc: "",
};

describe("onboarding form", () => {
  it("checks the same formats as the server", () => {
    expect(validGSTIN("29AAGCB7383J1Z4")).toBe(true);
    expect(validGSTIN("29AAGCB7383J1Z5")).toBe(false);
    expect(validMobile("+91 98300 12345")).toBe(true);
    expect(validMobile("5830012345")).toBe(false);
    const legal = checkStep("legal", { ...blank, fssai_number: "123", pan: "abcpd1234e", gstin: "29AAGCB7383J1Z4" }, undefined, false);
    expect(legal).toEqual({ fssai_number: "format", gstin: "pan_mismatch" });
  });

  it("flags blanks only when moving on", () => {
    expect(checkStep("outlet", blank, undefined, false)).toEqual({});
    expect(Object.keys(checkStep("outlet", blank, undefined, true))).toContain("location");
  });

  it("asks to type the account number twice, unless one is saved", () => {
    const f = { ...blank, bank_holder_name: "Mita", bank_ifsc: "SBIN0001234", bank_account_number: "000123456789", bank_account_confirm: "000123456788" };
    expect(checkStep("bank", f, undefined, true)).toEqual({ bank_account_confirm: "mismatch" });
    const saved = { bank_account_last4: "6789", missing: [] } as unknown as Application;
    expect(checkStep("bank", { ...f, bank_account_number: "", bank_account_confirm: "" }, saved, true)).toEqual({});
  });

  it("finds the step to go back to", () => {
    expect(stepOf("doc_pan_card")).toBe("documents");
    expect(firstStep(["contract", "bank_ifsc", "doc_pan_card"])).toBe("bank");
    expect(firstStep([])).toBeNull();
  });

  it("converts rupees and cuisines", () => {
    const input = toInput({ ...blank, cost_for_two: "450", cuisines: "Bengali, bengali , Thali,", lat: 22.5, lng: 88.3 });
    expect(input.avg_cost_for_two_paise).toBe(45000);
    expect(input.cuisines).toEqual(["Bengali", "bengali", "Thali"]);
    expect(input.location).toEqual({ lat: 22.5, lng: 88.3 });
    const back = toForm({ ...input, contact_phone: "+919830012345", location: { lat: 1, lng: 2 }, bank_account_last4: "1234" } as unknown as Application);
    expect(back.contact_phone).toBe("9830012345");
    expect(back.cost_for_two).toBe("450");
  });
});
