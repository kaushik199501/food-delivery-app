import type { RiderRisk, RiskCase, RiskKind } from "@fd/api-client";

export const KIND_LABEL: Record<RiskKind, string> = {
  shared_phone: "Several accounts on one phone",
  coupon_door: "New-customer coupons at one door",
  refunds: "Many refunds",
};

const inr = (paise: number) => `₹${(paise / 100).toLocaleString("en-IN", { maximumFractionDigits: 2 })}`;

/** What the check found, in a sentence. */
export function caseText(c: Pick<RiskCase, "kind" | "detail" | "accounts">): string {
  const n = c.accounts.length;
  const d = c.detail;
  switch (c.kind) {
    case "shared_phone":
      return `${n} accounts ordered from the same phone or browser. It can be a family or a shop, or one person collecting offers.`;
    case "coupon_door":
      return `${n} accounts at “${d.address ?? "one address"}” used ${(d.codes ?? []).join(", ")} in 30 days, ${inr(d.discount_paise ?? 0)} off in all. Check that the address names a flat: a building without one can be neighbours.`;
    case "refunds":
      return `${d.refunds ?? 0} refunded complaints in 30 days on ${d.orders ?? 0} delivered orders, ${inr(d.refund_paise ?? 0)} in all. Until you close this case their complaints wait for a person.`;
  }
}

/** What a rider's phone reported, in a sentence. */
export function riderText(r: Pick<RiderRisk, "mocked" | "jumps" | "worst_kmh">): string {
  const parts: string[] = [];
  if (r.mocked > 0) parts.push(`${r.mocked} ${r.mocked === 1 ? "position" : "positions"} came from a fake GPS app`);
  if (r.jumps > 0) parts.push(`${r.jumps} ${r.jumps === 1 ? "jump" : "jumps"} no vehicle can make, the fastest at ${r.worst_kmh.toLocaleString("en-IN")} km/h`);
  return `${parts.join(", and ")}.`;
}
