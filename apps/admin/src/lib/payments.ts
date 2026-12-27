import type { Order } from "@fd/api-client";

/** How the customer pays, in words staff use. */
export function payLabel(o: Pick<Order, "payment_method" | "payment_status" | "refund_to">): string {
  const how = o.payment_method === "cod" ? "Cash on delivery" : o.payment_method === "wallet" ? "Wallet" : "Online";
  if (o.payment_status === "refunded") {
    const to = o.refund_to === "wallet" || o.payment_method === "wallet" ? "to wallet" : "to original payment";
    return `${how} · refunded ${to}`;
  }
  if (o.payment_status === "paid") return `${how} · paid`;
  return o.payment_method === "cod" ? `${how} · collect at the door` : `${how} · not paid yet`;
}

export const RECON_KIND: Record<string, { label: string; hint: string }> = {
  missing_at_gateway: { label: "Only in our books", hint: "We marked it paid but the gateway has no such payment. Check before refunding anyone." },
  missing_here: { label: "Only at the gateway", hint: "The gateway took the money but we never saw it. The order may need a refund." },
  amount_differs: { label: "Amounts differ", hint: "Both sides have the payment with different amounts." },
};

/** Yesterday's date in Kolkata as YYYY-MM-DD (the day the nightly check covers). */
export function kolkataYesterday(now = new Date()): string {
  const d = new Date(now.getTime() + 5.5 * 3600_000 - 86400_000);
  return d.toISOString().slice(0, 10);
}
