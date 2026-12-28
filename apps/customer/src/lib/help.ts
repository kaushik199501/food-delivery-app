import type { Order, Ticket, TicketIssue } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

/** Problems that name dishes, and the ones that need a photo (server rules, kept in step). */
export const ITEM_ISSUES: TicketIssue[] = ["missing_items", "wrong_items", "damaged", "quality"];
export const MAX_PHOTOS = 3;

export const ISSUE_TEXT: Record<TicketIssue, { title: MessageKey; hint: MessageKey }> = {
  missing_items: { title: "help.issue.missing", hint: "help.issue.missingHint" },
  wrong_items: { title: "help.issue.wrong", hint: "help.issue.wrongHint" },
  damaged: { title: "help.issue.damaged", hint: "help.issue.damagedHint" },
  quality: { title: "help.issue.quality", hint: "help.issue.qualityHint" },
  not_delivered: { title: "help.issue.notDelivered", hint: "help.issue.notDeliveredHint" },
  payment: { title: "help.issue.payment", hint: "help.issue.paymentHint" },
  other: { title: "help.issue.other", hint: "help.issue.otherHint" },
};

/** How many of each order line the customer is reporting, by line number. */
export type Picks = Record<number, number>;

export function setPick(picks: Picks, lineNo: number, qty: number, max: number): Picks {
  const n = Math.max(0, Math.min(max, qty));
  const next = { ...picks };
  if (n === 0) delete next[lineNo];
  else next[lineNo] = n;
  return next;
}

export function pickedLines(picks: Picks): { line_no: number; quantity: number }[] {
  return Object.entries(picks)
    .map(([k, v]) => ({ line_no: Number(k), quantity: v }))
    .sort((a, b) => a.line_no - b.line_no);
}

/** Rough value of the reported dishes (before any discount share) for the form's summary. */
export function pickedValue(order: Pick<Order, "items">, picks: Picks): number {
  return order.items.reduce((sum, l) => sum + (l.line_no ? (picks[l.line_no] ?? 0) * l.unit_price_paise : 0), 0);
}

/** What's still missing before the form can be sent, or null when it's ready. */
export function missingStep(
  issue: TicketIssue,
  picks: Picks,
  photos: number,
  note: string,
  photoIssues: TicketIssue[],
): MessageKey | null {
  if (ITEM_ISSUES.includes(issue) && pickedLines(picks).length === 0) return "help.needItems";
  if (photoIssues.includes(issue) && photos === 0) return "help.needPhoto";
  if ((issue === "payment" || issue === "other") && note.trim() === "") return "help.needNote";
  return null;
}

/** The headline and colour of a complaint's state. */
export function ticketState(t: Pick<Ticket, "status" | "refund_paise">): { key: MessageKey; tone: "good" | "wait" | "plain" } {
  if (t.status === "open") return { key: "help.state.open", tone: "wait" };
  if (t.status === "resolved" && t.refund_paise > 0) return { key: "help.state.refunded", tone: "good" };
  if (t.status === "resolved") return { key: "help.state.resolved", tone: "plain" };
  return { key: "help.state.rejected", tone: "plain" };
}

/** Whether to offer "refund to my original payment": only online payments have one. */
export function canRefundToSource(o: Pick<Order, "payment_method" | "payment_status">): boolean {
  return o.payment_method === "online" && o.payment_status !== "pending";
}
