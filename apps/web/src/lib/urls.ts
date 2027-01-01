/** The restaurant's page. The name is only for people and search engines; the id decides. */
export function restaurantPath(r: { id: string; slug?: string }, dish?: string): string {
  return `/restaurant/${r.id}${r.slug ? `/${encodeURIComponent(r.slug)}` : ""}${dish ? `?dish=${encodeURIComponent(dish)}` : ""}`;
}

/** Where to go after login: only a page of this site, never another address. */
export function safeNext(next: string | null | undefined): string {
  if (!next || !/^\/(?![/\\])[^\s\\]*$/.test(next) || next.startsWith("/login")) return "/";
  return next;
}

export const loginPath = (next: string) => `/login?next=${encodeURIComponent(next)}`;

/** JSON for a <script> tag: "<" is escaped so no text can close the tag. */
export const scriptJson = (v: unknown) => JSON.stringify(v).replace(/</g, "\\u003c");
