// Two small cookies let the server render the right language and area on the
// first visit of a page. Neither is used for tracking.
export const LOCALE_COOKIE = "fd_locale";
export const SPOT_COOKIE = "fd_spot";

const YEAR = 365 * 24 * 3600;

export function writeCookie(name: string, value: string): void {
  const secure = window.location.protocol === "https:" ? "; Secure" : "";
  document.cookie = `${name}=${encodeURIComponent(value)}; Path=/; Max-Age=${YEAR}; SameSite=Lax${secure}`;
}
