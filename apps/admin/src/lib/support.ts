import type { Ticket, TicketDecision } from "@fd/api-client";

export const ISSUES: Record<Ticket["issue"], string> = {
  missing_items: "Missing items",
  wrong_items: "Wrong items",
  damaged: "Spilled or damaged",
  quality: "Food quality",
  not_delivered: "Didn't arrive",
  payment: "Payment or refund",
  other: "Something else",
};

export const DECISION_FAULTS: {
  value: TicketDecision["fault"];
  label: string;
  hint: string;
}[] = [
  {
    value: "restaurant",
    label: "The restaurant",
    hint: "Its share of the refund comes off its next payout",
  },
  {
    value: "rider",
    label: "The rider",
    hint: "We pay; the rider's record notes it",
  },
  { value: "platform", label: "Us", hint: "We pay" },
  { value: "customer", label: "The customer", hint: "Usually with no refund" },
  {
    value: "none",
    label: "Nobody",
    hint: "Nothing went wrong; usually with no refund",
  },
];

/** What the restaurant's charge will be for a decision; mirrors the server (support rules). */
export function previewCharge(
  refundPaise: number,
  foodPaise: number,
  fault: TicketDecision["fault"],
  pct: number,
): number {
  if (fault !== "restaurant" || refundPaise <= 0) return 0;
  return Math.floor((Math.min(refundPaise, foodPaise) * pct) / 100);
}

/** A form problem in words, or null when the decision can be sent. */
export function decisionProblem(
  d: { rupees: string; note: string },
  maxPaise: number,
): string | null {
  const n = Number(d.rupees);
  if (d.rupees.trim() === "" || !Number.isFinite(n) || n < 0)
    return "Enter a refund amount (0 for none).";
  if (Math.round(n * 100) > maxPaise)
    return "That's more than the customer can still get back for this order.";
  if (!d.note.trim()) return "Write a note for the customer: they'll see it.";
  return null;
}

/** How a complaint shows in the desk list: one tone per state. */
export function deskState(t: Pick<Ticket, "status" | "restaurant_status">): {
  value: string;
  label: string;
} {
  if (t.restaurant_status === "disputed")
    return { value: "pending", label: "restaurant disputes" };
  if (t.status === "open")
    return { value: "pending", label: "needs a decision" };
  if (t.status === "rejected") return { value: "bad", label: "turned down" };
  return {
    value: "ok",
    label: t.restaurant_status === "waived" ? "charge waived" : "refunded",
  };
}
