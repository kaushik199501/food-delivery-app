import { describe, expect, it } from "vitest";

import { campaignContent, campaignProblem, emptyDraft, threadUser } from "./messages";

describe("campaigns", () => {
  it("needs a name and an English message", () => {
    const d = emptyDraft();
    expect(campaignProblem("", "push", d)).toMatch(/name/);
    expect(campaignProblem("Rain offer", "push", d)).toMatch(/English/);
    d.en.body = "20% off tonight";
    expect(campaignProblem("Rain offer", "push", d)).toBeNull();
  });

  it("keeps text messages short", () => {
    const d = emptyDraft();
    d.en.body = "x".repeat(301);
    expect(campaignProblem("a", "sms", d)).toMatch(/longer than 300/);
    expect(campaignProblem("a", "push", d)).toBeNull();
  });

  it("sends only the languages written", () => {
    const d = emptyDraft();
    d.en = { title: " Hi ", body: " Body " };
    d.bn.title = "শিরোনাম";
    expect(campaignProblem("a", "push", d)).toMatch(/bn title has no message/);
    expect(campaignContent(d)).toEqual({ en: { title: "Hi", body: "Body" } });
  });

  it("reads the user from a support thread", () => {
    expect(threadUser("support:abc")).toBe("abc");
    expect(threadUser("order:abc")).toBe("");
  });
});
