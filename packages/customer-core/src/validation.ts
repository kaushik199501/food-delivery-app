// Client-side checks that mirror the identity service, so users get instant
// feedback. The server stays the authority.

export const MIN_AGE = 18;

/** Keeps digits only and drops a leading +91 / 91 / 0. Returns at most 10 digits. */
export function cleanPhone(input: string): string {
  let d = input.replace(/\D/g, "");
  if (d.length > 10 && d.startsWith("91")) d = d.slice(2);
  if (d.length > 10 && d.startsWith("0")) d = d.slice(1);
  return d.slice(0, 10);
}

export function isValidPhone(digits: string): boolean {
  return /^[6-9]\d{9}$/.test(digits);
}

/** Shows 98300 12345 while typing. */
export function formatPhone(digits: string): string {
  return digits.length > 5 ? `${digits.slice(0, 5)} ${digits.slice(5)}` : digits;
}

export function ageOn(dob: Date, today: Date): number {
  let age = today.getFullYear() - dob.getFullYear();
  const m = today.getMonth() - dob.getMonth();
  if (m < 0 || (m === 0 && today.getDate() < dob.getDate())) age--;
  return age;
}

/** YYYY-MM-DD in local time (what the API expects). */
export function toISODate(d: Date): string {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}
