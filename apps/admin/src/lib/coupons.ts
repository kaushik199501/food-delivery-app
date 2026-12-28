import type { Coupon, CouponInput } from "@fd/api-client";

import { toLocalInput } from "./banners";

export const KINDS: { value: CouponInput["kind"]; label: string; hint: string }[] = [
  { value: "percent", label: "Percent off the food", hint: "Set a cap so big orders don't get huge discounts." },
  { value: "flat", label: "Amount off the food", hint: "The minimum order must be at least the amount off." },
  { value: "free_delivery", label: "Free delivery", hint: "Takes the delivery fee off. Always paid by the platform." },
];

/** What the form holds: rupees and percent as people type them. */
export type CouponForm = {
  id?: string;
  code: string;
  title: string;
  description: string;
  kind: CouponInput["kind"];
  /** percent: "20"; flat: rupees "100" */
  amount: string;
  maxOff: string;
  minOrder: string;
  fundedBy: CouponInput["funded_by"];
  restaurantId: string;
  perUser: string;
  totalLimit: string;
  firstOrderOnly: boolean;
  isPublic: boolean;
  startsAt: string;
  endsAt: string;
  isActive: boolean;
};

export const emptyCoupon: CouponForm = {
  code: "",
  title: "",
  description: "",
  kind: "percent",
  amount: "20",
  maxOff: "100",
  minOrder: "199",
  fundedBy: "platform",
  restaurantId: "",
  perUser: "1",
  totalLimit: "",
  firstOrderOnly: false,
  isPublic: true,
  startsAt: "",
  endsAt: "",
  isActive: true,
};

const rupees = (p: number) => (p ? String(p / 100) : "");
const paise = (s: string) => Math.round(Number(s || 0) * 100);

export function fromCoupon(c: Coupon): CouponForm {
  return {
    id: c.id,
    code: c.code,
    title: c.title,
    description: c.description,
    kind: c.kind,
    amount: c.kind === "percent" ? String(c.value / 100) : c.kind === "flat" ? rupees(c.value) : "",
    maxOff: rupees(c.max_discount_paise),
    minOrder: rupees(c.min_order_paise),
    fundedBy: c.funded_by,
    restaurantId: c.restaurant_id ?? "",
    perUser: String(c.per_user_limit),
    totalLimit: c.total_limit ? String(c.total_limit) : "",
    firstOrderOnly: c.first_order_only,
    isPublic: c.is_public,
    startsAt: toLocalInput(c.starts_at),
    endsAt: toLocalInput(c.ends_at),
    isActive: c.is_active,
  };
}

export function toCouponInput(f: CouponForm): CouponInput {
  const value = f.kind === "percent" ? Math.round(Number(f.amount || 0) * 100) : f.kind === "flat" ? paise(f.amount) : 0;
  return {
    code: f.code.trim().toUpperCase(),
    title: f.title,
    description: f.description,
    kind: f.kind,
    value,
    max_discount_paise: f.kind === "percent" ? paise(f.maxOff) : 0,
    min_order_paise: paise(f.minOrder),
    funded_by: f.kind === "free_delivery" ? "platform" : f.fundedBy,
    // A restaurant-paid coupon is for that restaurant; a platform one may be for one or all.
    restaurant_id: f.restaurantId || null,
    per_user_limit: Number(f.perUser || 1),
    total_limit: f.totalLimit ? Number(f.totalLimit) : null,
    first_order_only: f.firstOrderOnly,
    is_public: f.isPublic,
    starts_at: f.startsAt ? new Date(f.startsAt).toISOString() : null,
    ends_at: f.endsAt ? new Date(f.endsAt).toISOString() : null,
    is_active: f.isActive,
  };
}

/** "20% off up to ₹100 on ₹199+" for the list. */
export function describe(c: Pick<Coupon, "kind" | "value" | "max_discount_paise" | "min_order_paise">): string {
  const inr = (p: number) => `₹${(p / 100).toLocaleString("en-IN")}`;
  const what =
    c.kind === "percent"
      ? `${c.value / 100}% off${c.max_discount_paise ? ` up to ${inr(c.max_discount_paise)}` : ""}`
      : c.kind === "flat"
        ? `${inr(c.value)} off`
        : "Free delivery";
  return c.min_order_paise ? `${what} on ${inr(c.min_order_paise)}+` : what;
}

export type CouponStatus = "live" | "scheduled" | "ended" | "off" | "used_up";

export function couponStatus(c: Pick<Coupon, "is_active" | "starts_at" | "ends_at" | "total_limit" | "uses">, now = new Date()): CouponStatus {
  if (!c.is_active) return "off";
  if (c.ends_at && new Date(c.ends_at) <= now) return "ended";
  if (c.total_limit && c.uses >= c.total_limit) return "used_up";
  if (c.starts_at && new Date(c.starts_at) > now) return "scheduled";
  return "live";
}
