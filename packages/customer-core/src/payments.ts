export type PayChoice = "online" | "cod" | "wallet";

/** The gateway may hand back a path on the orders service (test gateway) or a full URL. */
export function absoluteUrl(url: string, base: string): string {
  if (/^https?:\/\//i.test(url)) return url;
  return base.replace(/\/+$/, "") + "/" + url.replace(/^\/+/, "");
}

/** "mm:ss" left until `until`, or null once it has passed. */
export function timeLeft(until: string | undefined, now: number): string | null {
  if (!until) return null;
  const s = Math.floor((new Date(until).getTime() - now) / 1000);
  if (!Number.isFinite(s) || s <= 0) return null;
  const m = Math.floor(s / 60);
  return `${m}:${String(s % 60).padStart(2, "0")}`;
}

/** Wallet is offered only when it covers the whole bill. */
export function walletCovers(balance: number | undefined, total: number | undefined): boolean {
  return !!balance && !!total && balance >= total;
}
