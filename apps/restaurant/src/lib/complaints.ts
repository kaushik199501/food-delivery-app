import type { Ticket } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

/** The label and colour for what a complaint means for the restaurant. */
export function chargeState(t: Pick<Ticket, "status" | "restaurant_status" | "restaurant_charge_paise">): { key: MessageKey; cls: string } {
  switch (t.restaurant_status) {
    case "pending":
      return { key: "rest.comp.pending", cls: "pill pill-warn" };
    case "accepted":
      return { key: "rest.comp.accepted", cls: "pill" };
    case "disputed":
      return { key: "rest.comp.disputed", cls: "pill pill-warn" };
    case "upheld":
      return { key: "rest.comp.upheld", cls: "pill" };
    case "waived":
      return { key: "rest.comp.waived", cls: "pill pill-ok" };
    default:
      return t.status === "open" ? { key: "rest.comp.reviewing", cls: "pill" } : { key: "rest.comp.noCharge", cls: "pill pill-ok" };
  }
}

/** Waiting ones first, then newest. The server already sends newest first. */
export function sortForAnswer<T extends Pick<Ticket, "restaurant_status">>(ts: T[]): T[] {
  return [...ts].sort((a, b) => Number(b.restaurant_status === "pending") - Number(a.restaurant_status === "pending"));
}

export const ISSUE_KEY: Record<Ticket["issue"], MessageKey> = {
  missing_items: "help.issue.missing",
  wrong_items: "help.issue.wrong",
  damaged: "help.issue.damaged",
  quality: "help.issue.quality",
  not_delivered: "help.issue.notDelivered",
  payment: "help.issue.payment",
  other: "help.issue.other",
};
