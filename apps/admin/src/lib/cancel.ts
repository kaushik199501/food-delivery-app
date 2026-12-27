import type { Fault, Order, RefundUse, Safeguards } from "@fd/api-client";

export const FAULTS: { value: Fault; label: string }[] = [
  { value: "customer", label: "The customer" },
  { value: "restaurant", label: "The restaurant" },
  { value: "rider", label: "The rider" },
  { value: "platform", label: "Us (app, dispatch, ops)" },
];

const rupees = (p: number) =>
  new Intl.NumberFormat("en-IN", { style: "currency", currency: "INR", minimumFractionDigits: p % 100 === 0 ? 0 : 2 }).format(p / 100);

/**
 * What cancelling will do with the money, in words, before staff confirm.
 * Mirrors the server's rules (orders.Settle); the server decides.
 */
export function previewCancel(o: Pick<Order, "status" | "payment_status" | "bill">, fault: Fault, g: Pick<Safeguards, "restaurant_fault_penalty_pct">): string[] {
  const started = o.status === "accepted" || o.status === "ready" || o.status === "picked_up";
  const paid = o.payment_status === "paid" ? o.bill.total_paise : 0;
  const food = o.bill.items_total_paise - (o.bill.restaurant_discount_paise ?? 0);
  const out: string[] = [];
  if (fault === "customer" && started) {
    out.push(paid ? `No refund: the customer keeps paying ${rupees(paid)}.` : "Nothing to refund (cash order).");
    out.push("The restaurant is paid for the food it made.");
    return out;
  }
  out.push(paid ? `The customer gets ${rupees(paid)} back.` : "Nothing to refund (not paid yet or cash).");
  if (!started) return out;
  if (fault === "restaurant") {
    const p = Math.floor((food * g.restaurant_fault_penalty_pct) / 100);
    out.push(p ? `The restaurant pays a ${rupees(p)} penalty (${g.restaurant_fault_penalty_pct}% of the food).` : "No penalty for the restaurant.");
  } else {
    out.push("We pay the restaurant for the food it made.");
  }
  return out;
}

/** "2 of 3 refunds, ₹640 of ₹1,000 this month". */
export function refundUseText(u: RefundUse): string {
  return `${u.count} of ${u.limit_count} refunds, ${rupees(u.paise)} of ${rupees(u.limit_paise)} this month`;
}

/** What happened on a closed order, for the detail page. */
export function outcomeText(o: Pick<Order, "fault" | "refund_paise" | "restaurant_compensated" | "restaurant_penalty_paise">): string[] {
  if (!o.fault) return [];
  const who = FAULTS.find((f) => f.value === o.fault)?.label ?? o.fault;
  const out = [`Caused by: ${who.toLowerCase()}`];
  out.push(o.refund_paise ? `Refunded ${rupees(o.refund_paise)}` : "No refund");
  if (o.restaurant_compensated) out.push("Restaurant paid for the food");
  if (o.restaurant_penalty_paise) out.push(`Restaurant penalty ${rupees(o.restaurant_penalty_paise)}`);
  return out;
}
