/**
 * Server side of login for the web apps (Next.js route handlers): staff with
 * email, password and TOTP; customers of the website with a phone code.
 *
 * The browser never sees the refresh token: it lives in an httpOnly,
 * SameSite=Strict cookie scoped to the session routes. The access token
 * (15 min) is returned to the page and kept in memory only. Every route
 * requires the `X-FD-Session: 1` header, which a cross-site form can't send,
 * as a second CSRF guard on top of SameSite.
 *
 * Mount with one catch-all route, e.g. app/api/session/[action]/route.ts:
 *
 *   const session = createSessionRoutes({ identityUrl, app: "restaurant" });
 *   export const POST = (req, ctx) => session.handle(req, (await ctx.params).action);
 */
import type { LoginResult, Tokens } from "@fd/api-client";

export interface SessionOptions {
  /** Identity service base URL as seen from the Next.js server. */
  identityUrl: string;
  app: "restaurant" | "admin" | "customer";
  /** Cookie name; defaults to fd_<app>_refresh. */
  cookieName?: string;
  /** Path the cookie is sent on; defaults to /api/session. */
  cookiePath?: string;
  /** Set false only for http://localhost in dev. */
  secure?: boolean;
  fetch?: typeof globalThis.fetch;
  /** Restaurant app only: lets new partners create an account. */
  partnerSignup?: boolean;
}

/** What the page gets back: tokens without the refresh token. */
export type PublicTokens = Omit<Tokens, "refresh_token" | "refresh_expires_at">;
export type PublicLoginResult = Omit<LoginResult, "tokens"> & { tokens?: PublicTokens };

export const SESSION_HEADER = "X-FD-Session";

const ACTIONS = ["login", "totp-setup", "totp-confirm", "totp-verify", "refresh", "logout", "partner-signup", "otp-request", "otp-verify", "signup"] as const;
export type SessionAction = (typeof ACTIONS)[number];

const TOTP_PATHS = {
  "totp-setup": "/v1/auth/totp/setup",
  "totp-confirm": "/v1/auth/totp/confirm",
  "totp-verify": "/v1/auth/totp/verify",
} as const;

/** The customer website logs in by phone only; the dashboards by email only. */
const PHONE_ACTIONS: readonly SessionAction[] = ["otp-request", "otp-verify", "signup"];
const SHARED_ACTIONS: readonly SessionAction[] = ["refresh", "logout"];

const PHONE_PATHS = {
  "otp-request": "/v1/auth/otp/request",
  "otp-verify": "/v1/auth/otp/verify",
  signup: "/v1/auth/signup",
} as const;

export function createSessionRoutes(opts: SessionOptions) {
  const cookieName = opts.cookieName ?? `fd_${opts.app}_refresh`;
  const cookiePath = opts.cookiePath ?? "/api/session";
  const secure = opts.secure ?? true;
  const doFetch = opts.fetch ?? globalThis.fetch.bind(globalThis);

  function cookie(value: string, expires: Date): string {
    return [
      `${cookieName}=${encodeURIComponent(value)}`,
      `Path=${cookiePath}`,
      `Expires=${expires.toUTCString()}`,
      "HttpOnly",
      "SameSite=Strict",
      secure ? "Secure" : "",
    ]
      .filter(Boolean)
      .join("; ");
  }

  function readCookie(req: Request): string | null {
    const header = req.headers.get("cookie") ?? "";
    for (const part of header.split(";")) {
      const [k, ...v] = part.trim().split("=");
      if (k === cookieName) return decodeURIComponent(v.join("="));
    }
    return null;
  }

  function json(status: number, body: unknown, setCookie?: string): Response {
    const headers = new Headers({ "Content-Type": "application/json", "Cache-Control": "no-store" });
    if (setCookie) headers.append("Set-Cookie", setCookie);
    return new Response(JSON.stringify(body), { status, headers });
  }

  const fail = (status: number, code: string, message: string) => json(status, { error: { code, message } });

  async function call(path: string, body: unknown, forwardedFor?: string | null): Promise<Response> {
    const headers: Record<string, string> = { "Content-Type": "application/json" };
    // Identity rate-limits sign-ups per visitor, so pass on who is asking.
    if (forwardedFor) headers["X-Forwarded-For"] = forwardedFor;
    return doFetch(`${opts.identityUrl}${path}`, { method: "POST", headers, body: JSON.stringify(body) });
  }

  /** Passes identity's answer through, moving any refresh token into the cookie. */
  async function relay(res: Response): Promise<Response> {
    const text = await res.text();
    if (!res.ok) return new Response(text, { status: res.status, headers: { "Content-Type": "application/json" } });
    if (!text) return json(200, {}); // "code sent" has no body
    const body = JSON.parse(text) as LoginResult;
    if (!body.tokens) return json(200, body);
    const { refresh_token, refresh_expires_at, ...rest } = body.tokens;
    const out: PublicLoginResult = { ...body, tokens: rest };
    return json(200, out, cookie(refresh_token, new Date(refresh_expires_at)));
  }

  async function readBody(req: Request): Promise<Record<string, unknown> | null> {
    try {
      const b: unknown = await req.json();
      return b && typeof b === "object" ? (b as Record<string, unknown>) : null;
    } catch {
      return null;
    }
  }

  const str = (v: unknown) => (typeof v === "string" ? v : "");

  async function handle(req: Request, action: string): Promise<Response> {
    if (req.method !== "POST") return fail(405, "method_not_allowed", "use POST");
    if (req.headers.get(SESSION_HEADER) !== "1") return fail(403, "forbidden", "missing session header");
    if (!(ACTIONS as readonly string[]).includes(action)) return fail(404, "not_found", "no such session action");

    const act = action as SessionAction;
    if (!SHARED_ACTIONS.includes(act) && PHONE_ACTIONS.includes(act) !== (opts.app === "customer")) {
      return fail(404, "not_found", "no such session action");
    }
    switch (act) {
      case "otp-request":
      case "otp-verify":
      case "signup": {
        const b = await readBody(req);
        if (!b) return fail(400, "invalid_request", "body must be JSON");
        const payload =
          act === "signup"
            ? { signup_token: str(b.signup_token), full_name: str(b.full_name), date_of_birth: str(b.date_of_birth) }
            : { phone: str(b.phone), app: opts.app, ...(act === "otp-verify" ? { code: str(b.code) } : {}) };
        // Codes are rate-limited per visitor, so identity must see who is asking.
        return relay(await call(PHONE_PATHS[act], payload, req.headers.get("x-forwarded-for")));
      }
      case "login": {
        const b = await readBody(req);
        if (!b) return fail(400, "invalid_request", "body must be JSON");
        return relay(await call("/v1/auth/login", { email: str(b.email), password: str(b.password), app: opts.app }));
      }
      case "totp-setup":
      case "totp-confirm":
      case "totp-verify": {
        const b = await readBody(req);
        if (!b) return fail(400, "invalid_request", "body must be JSON");
        const path = TOTP_PATHS[act];
        const payload: Record<string, string> = { mfa_token: str(b.mfa_token) };
        if (act !== "totp-setup") payload.code = str(b.code);
        return relay(await call(path, payload));
      }
      case "refresh": {
        const rt = readCookie(req);
        // No cookie is the normal first visit, not an error: answer 200 so the
        // browser console stays clean and the page simply shows the login form.
        if (!rt) return json(200, { status: "signed_out" });
        const res = await call("/v1/auth/refresh", { refresh_token: rt });
        if (!res.ok) {
          // Dead or reused refresh token: drop the cookie so the page shows login.
          const out = await res.text();
          const headers = new Headers({ "Content-Type": "application/json" });
          headers.append("Set-Cookie", cookie("", new Date(0)));
          return new Response(out, { status: res.status, headers });
        }
        return relay(res);
      }
      case "partner-signup": {
        if (!opts.partnerSignup) return fail(404, "not_found", "no such session action");
        const b = await readBody(req);
        if (!b) return fail(400, "invalid_request", "body must be JSON");
        const payload = { email: str(b.email), full_name: str(b.full_name), password: str(b.password), date_of_birth: str(b.date_of_birth) };
        return relay(await call("/v1/auth/partner/signup", payload, req.headers.get("x-forwarded-for")));
      }
      case "logout": {
        const rt = readCookie(req);
        if (rt) await call("/v1/auth/logout", { refresh_token: rt }).catch(() => undefined);
        return new Response(null, { status: 204, headers: { "Set-Cookie": cookie("", new Date(0)) } });
      }
    }
  }

  return { handle, cookieName };
}
