import type { IncentiveInput } from "@fd/api-client";

export const KYC_LABEL: Record<string, string> = { none: "Not started", verified: "Verified", failed: "Checks failed" };
export const KYC_TONE: Record<string, string> = { none: "pending", verified: "active", failed: "failed" };

export const LEVEL_LABEL: Record<string, string> = { bronze: "Bronze", silver: "Silver", gold: "Gold" };

export const VEHICLE_LABEL: Record<string, string> = {
  bicycle: "Bicycle",
  scooter: "Scooter",
  motorbike: "Motorbike",
  ev_scooter: "Electric scooter",
  "": "—",
};

/** Checks a deposit the admin typed in rupees against the cash the rider holds. Returns paise or a message. */
export function depositPaise(rupeesTyped: string, holdingPaise: number): number | string {
  const n = Number(rupeesTyped.trim());
  if (!rupeesTyped.trim() || !Number.isFinite(n) || n <= 0) return "Type the amount handed in";
  const p = Math.round(n * 100);
  if (p > holdingPaise) return "That's more than the rider holds";
  return p;
}

/** Turns the incentive form (rupees, text) into the API body, or a message. */
export function incentiveBody(f: { title: string; zoneId: string; trips: string; bonus: string; from: string; to: string; active: boolean }): IncentiveInput | string {
  const trips = Number(f.trips);
  const bonus = Math.round(Number(f.bonus) * 100);
  if (!f.title.trim()) return "Give it a title riders will understand, e.g. \"Lunch rush: 8 trips\"";
  if (!Number.isInteger(trips) || trips < 1 || trips > 100) return "Trips needed must be 1 to 100";
  if (!Number.isFinite(bonus) || bonus < 100 || bonus > 500000) return "Bonus must be ₹1 to ₹5,000";
  if (!f.from || !f.to || f.to < f.from) return "Pick a start and end date (end on or after start)";
  return { title: f.title.trim(), zone_id: f.zoneId || null, trips_target: trips, bonus_paise: bonus, starts_on: f.from, ends_on: f.to, active: f.active };
}

/** "3 min ago" style age for SOS alerts. */
export function ago(iso: string, now = Date.now()): string {
  const m = Math.max(0, Math.round((now - Date.parse(iso)) / 60000));
  if (m < 1) return "just now";
  if (m < 60) return `${m} min ago`;
  const h = Math.floor(m / 60);
  return h < 24 ? `${h} h ago` : `${Math.floor(h / 24)} d ago`;
}

/** Today in India as YYYY-MM-DD (date inputs default to it). */
export function kolkataToday(now = new Date()): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(now);
}
