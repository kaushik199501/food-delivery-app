import type { Breach } from "@fd/api-client";

/** The DPDP Rules ask for a full report to the Board within 72 hours. */
export const REPORT_HOURS = 72;

export const KIND_LABELS: Record<string, string> = {
  names: "Names",
  phone_numbers: "Phone numbers",
  emails: "Emails",
  addresses: "Addresses",
  locations: "Locations",
  orders: "Orders",
  payments: "Payments",
  kyc_documents: "ID documents",
  bank_details: "Bank details",
  messages: "Messages",
  passwords: "Passwords",
};

/** What's still owed on a breach, most urgent first, as short sentences. */
export function owed(b: Pick<Breach, "detected_at" | "board_notified_at" | "people_notified_at" | "status">, now = Date.now()): string[] {
  if (b.status === "closed") return [];
  const out: string[] = [];
  if (!b.board_notified_at) {
    const left = Date.parse(b.detected_at) + REPORT_HOURS * 3_600_000 - now;
    const h = Math.floor(Math.abs(left) / 3_600_000);
    out.push(left >= 0 ? `Report to the Data Protection Board: ${h} h left` : `Report to the Data Protection Board is ${h} h late`);
  }
  if (!b.people_notified_at) out.push("Tell the people affected");
  return out;
}

/** A datetime-local value (local time) to ISO, or null when empty. */
export function fromLocal(v: string): string | null {
  return v ? new Date(v).toISOString() : null;
}

/** ISO to a datetime-local value in local time. */
export function toLocal(iso?: string | null): string {
  if (!iso) return "";
  const d = new Date(iso);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}
