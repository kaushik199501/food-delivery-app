/**
 * Browser side of login: talks to the app's own /api/session routes
 * and keeps the access token in memory (never in localStorage).
 */
import type { Tokens, TokenStore } from "@fd/api-client";

import type { PublicLoginResult, PublicTokens } from "./server";

export type { PublicLoginResult, PublicTokens };

export interface WebSession {
  /** TokenStore for createApi. */
  store: TokenStore;
  /** Pass as createApi's `refresh`. Shared across parallel callers. */
  refresh: () => Promise<Tokens | null>;
  /** Current tokens, or null when logged out. */
  current: () => Tokens | null;
  /** Calls a session action; on success with tokens, the session is set. */
  action: (action: "login" | "totp-setup" | "totp-confirm" | "totp-verify" | "partner-signup" | "otp-request" | "otp-verify" | "signup", body: Record<string, string>) => Promise<ActionResult>;
  logout: () => Promise<void>;
  /** Called with the new tokens (or null) whenever they change. */
  subscribe: (fn: (t: Tokens | null) => void) => () => void;
}

export type ActionResult =
  | { ok: true; result: PublicLoginResult & { secret?: string; otpauth_url?: string } }
  | { ok: false; status: number; code: string; message: string };

// The rest of the app expects full Tokens; the refresh token stays in the cookie.
const asTokens = (t: PublicTokens): Tokens => ({ ...t, refresh_token: "", refresh_expires_at: "" });

export function createWebSession(basePath = "/api/session", doFetch: typeof fetch = (...a) => fetch(...a)): WebSession {
  let tokens: Tokens | null = null;
  let inflight: Promise<Tokens | null> | null = null;
  const listeners = new Set<(t: Tokens | null) => void>();

  function set(t: Tokens | null) {
    tokens = t;
    for (const fn of listeners) fn(t);
  }

  async function post(action: string, body?: unknown): Promise<Response> {
    return doFetch(`${basePath}/${action}`, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", "X-FD-Session": "1" },
      body: body === undefined ? "{}" : JSON.stringify(body),
    });
  }

  async function refresh(): Promise<Tokens | null> {
    inflight ??= (async () => {
      try {
        // Refresh tokens work once. Two tabs refreshing at the same moment would
        // send the same one and be logged out, so tabs take turns.
        const send = () => post("refresh");
        const locks = typeof navigator === "undefined" ? undefined : navigator.locks;
        const res = await (locks ? locks.request(`fd-refresh:${basePath}`, send) : send());
        if (!res.ok) {
          set(null);
          return null;
        }
        const body = (await res.json()) as PublicLoginResult;
        const next = body.tokens ? asTokens(body.tokens) : null;
        set(next);
        return next;
      } catch {
        // Network trouble: keep what we have; the next call tries again.
        return tokens;
      } finally {
        inflight = null;
      }
    })();
    return inflight;
  }

  return {
    store: {
      get: () => tokens,
      set: (t) => set(t),
    },
    refresh,
    current: () => tokens,
    async action(action, body) {
      const res = await post(action, body);
      const data = (await res.json().catch(() => ({}))) as Record<string, unknown>;
      if (!res.ok) {
        const err = (data.error ?? {}) as { code?: string; message?: string };
        return { ok: false, status: res.status, code: err.code ?? "error", message: err.message ?? "" };
      }
      const result = data as PublicLoginResult & { secret?: string; otpauth_url?: string };
      if (result.tokens) set(asTokens(result.tokens));
      return { ok: true, result };
    },
    async logout() {
      await post("logout").catch(() => undefined);
      set(null);
    },
    subscribe(fn) {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
}
