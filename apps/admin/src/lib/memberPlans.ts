import type { AdminMemberPlan, MemberPlanInput } from "@fd/api-client";

/** What the form holds: rupees and percent as people type them. */
export type PlanForm = {
  id?: string;
  name: string;
  price: string;
  days: string;
  freeDelivery: boolean;
  freeDeliveryMin: string;
  percent: string;
  maxOff: string;
  discountMin: string;
  refundDays: string;
  isActive: boolean;
};

export const emptyPlan: PlanForm = {
  name: "",
  price: "149",
  days: "30",
  freeDelivery: true,
  freeDeliveryMin: "199",
  percent: "10",
  maxOff: "75",
  discountMin: "299",
  refundDays: "7",
  isActive: true,
};

const rupees = (p: number) => (p ? String(p / 100) : "");
const paise = (s: string) => Math.round(Number(s || 0) * 100);

export const fromPlan = (p: AdminMemberPlan): PlanForm => ({
  id: p.id,
  name: p.name,
  price: rupees(p.price_paise),
  days: String(p.days),
  freeDelivery: p.free_delivery,
  freeDeliveryMin: rupees(p.free_delivery_min_paise),
  percent: p.discount_bps ? String(p.discount_bps / 100) : "",
  maxOff: rupees(p.discount_max_paise),
  discountMin: rupees(p.discount_min_paise),
  refundDays: String(p.refund_days),
  isActive: p.is_active,
});

export const toPlanInput = (f: PlanForm): MemberPlanInput => ({
  name: f.name,
  price_paise: paise(f.price),
  days: Math.round(Number(f.days || 0)),
  free_delivery: f.freeDelivery,
  free_delivery_min_paise: f.freeDelivery ? paise(f.freeDeliveryMin) : 0,
  discount_bps: Math.round(Number(f.percent || 0) * 100),
  discount_max_paise: paise(f.maxOff),
  discount_min_paise: paise(f.discountMin),
  refund_days: Math.round(Number(f.refundDays || 0)),
  is_active: f.isActive,
});

/** "Free delivery on ₹199+ · 10% off up to ₹75 on ₹299+" for the list. */
export function describePlan(p: AdminMemberPlan): string {
  const inr = (n: number) => `₹${(n / 100).toLocaleString("en-IN")}`;
  const from = (n: number) => (n ? ` on ${inr(n)}+` : "");
  return [
    ...(p.free_delivery ? [`Free delivery${from(p.free_delivery_min_paise)}`] : []),
    ...(p.discount_bps ? [`${p.discount_bps / 100}% off${p.discount_max_paise ? ` up to ${inr(p.discount_max_paise)}` : ""}${from(p.discount_min_paise)}`] : []),
  ].join(" · ");
}
