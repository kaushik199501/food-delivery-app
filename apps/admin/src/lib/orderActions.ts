import type { Order } from "@fd/api-client";

/** The most that can still go back to the customer: what they paid, less refunds already made. */
export function maxRefund(o: Pick<Order, "bill" | "refund_paise" | "payment_status">): number {
  if (o.payment_status !== "paid" && o.payment_status !== "refunded") return 0;
  return Math.max(0, o.bill.total_paise - (o.refund_paise ?? 0));
}

/** "120" or "120.50" rupees to paise; null when it isn't a number. */
export function parseRupees(s: string): number | null {
  const t = s.trim().replace(/[₹,\s]/g, "");
  if (!/^\d+(\.\d{1,2})?$/.test(t)) return null;
  return Math.round(Number(t) * 100);
}
