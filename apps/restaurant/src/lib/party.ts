import type { Party, PartyLine } from "@fd/api-client";

// Party orders (#43): turning what the customer asked for into a price.

/** One line of a price while it is being typed. */
export type PriceLine = { key: string; itemId?: string; name: string; options: string; quantity: string; price: string; isVeg: boolean };

const rupees = (paise: number) => String(paise / 100);

/** Starts from the last price sent, or from what was asked at menu prices. */
export function priceLines(p: Pick<Party, "lines" | "quote">): PriceLine[] {
  const from = p.quote?.lines ?? p.lines;
  if (!from.length) return [blankLine(0)];
  return from.map((l, n) => ({
    key: String(n),
    itemId: l.item_id,
    name: l.name,
    options: l.options,
    quantity: String(l.quantity),
    price: rupees(l.unit_price_paise),
    isVeg: l.is_veg,
  }));
}

export const blankLine = (key: number): PriceLine => ({ key: `new-${key}`, name: "", options: "", quantity: "1", price: "", isVeg: true });

/** Paise from "120" or "99.50", or null. */
export function toPaise(typed: string): number | null {
  const s = typed.replace(/[₹,\s]/g, "");
  if (!/^\d{1,7}(\.\d{1,2})?$/.test(s)) return null;
  return Math.round(Number(s) * 100);
}

/** The lines as the server wants them, or null when one isn't filled in. */
export function toQuote(lines: PriceLine[]): PartyLine[] | null {
  const out: PartyLine[] = [];
  for (const l of lines) {
    const quantity = /^\d{1,4}$/.test(l.quantity) ? Number(l.quantity) : 0;
    const paise = toPaise(l.price);
    if (!l.name.trim() || quantity < 1 || quantity > 2000 || !paise) return null;
    out.push({ ...(l.itemId ? { item_id: l.itemId } : {}), name: l.name.trim(), options: l.options, quantity, unit_price_paise: paise, is_veg: l.isVeg });
  }
  return out.length ? out : null;
}

/** What the filled-in lines come to so far. */
export const quoteTotal = (lines: PriceLine[]): number => lines.reduce((n, l) => n + (Number(l.quantity) || 0) * (toPaise(l.price) ?? 0), 0);

export type Groups = Record<"toAnswer" | "quoted" | "booked", Party[]>;

/** Open parties in the order someone has to act on them. */
export function groupParties(list: Party[]): Groups {
  const g: Groups = { toAnswer: [], quoted: [], booked: [] };
  for (const p of list) {
    if (p.status === "requested") g.toAnswer.push(p);
    else if (p.status === "quoted") g.quoted.push(p);
    else if (p.status === "confirmed" || p.status === "paid") g.booked.push(p);
  }
  g.toAnswer.sort((a, b) => a.reply_by.localeCompare(b.reply_by));
  return g;
}
