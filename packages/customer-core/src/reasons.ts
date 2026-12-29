// Order cancel and reject reasons arrive as codes (or, from support staff,
// as plain words). Codes get a friendly sentence in the customer's language.

const KNOWN = ["no_response", "customer_unreachable", "items_unavailable", "too_busy", "closing_soon"] as const;
type Known = (typeof KNOWN)[number];

function isKnown(r: string): r is Known {
  return (KNOWN as readonly string[]).includes(r);
}

/**
 * The i18n key for a reason code, the raw text for anything a person typed,
 * or null when there's nothing useful to show ("other").
 */
export function reasonText(reason: string | undefined, t: (key: `order.reason.${Known}`) => string): string | null {
  if (!reason || reason === "other") return null;
  return isKnown(reason) ? t(`order.reason.${reason}`) : reason;
}
