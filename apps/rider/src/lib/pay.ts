/** "250", "250.5" or "₹1,250.50" as paise; null when it isn't an amount. */
export function toPaise(text: string): number | null {
  const s = text.replace(/[₹,\s]/g, "");
  const m = /^(\d{1,7})(?:\.(\d{1,2}))?$/.exec(s);
  return m ? Number(m[1]) * 100 + Number((m[2] ?? "").padEnd(2, "0")) : null;
}

/** What to put in the amount field for a number of paise. */
export function rupeesText(paise: number): string {
  return paise % 100 === 0 ? String(paise / 100) : (paise / 100).toFixed(2);
}

/** Why an amount can't be taken: below the smallest or over the most. */
export function amountProblem(paise: number | null, min: number, max: number): "least" | "most" | null {
  if (paise === null || paise < min) return "least";
  return paise > max ? "most" : null;
}

/** Up to three round amounts to pick an advance from: the smallest, about half, and the most. */
export function advanceChoices(min: number, max: number): number[] {
  const half = Math.round(max / 2 / 5000) * 5000;
  return [...new Set([min, half, max])].filter((a) => a >= min && a <= max).sort((a, b) => a - b);
}
