import { describe, expect, it, vi } from "vitest";

import { createSessionRoutes } from "./server";

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

const tokens = {
  access_token: "at",
  access_expires_at: "2027-01-01T00:15:00Z",
  refresh_token: "rt-secret",
  refresh_expires_at: "2027-01-31T00:00:00Z",
  user: { id: "u1", full_name: "Owner", roles: [{ name: "restaurant_owner", scope: "r1" }] },
};

function req(action: string, body: unknown, headers: Record<string, string> = { "X-FD-Session": "1" }) {
  return new Request(`http://app/api/session/${action}`, { method: "POST", headers, body: JSON.stringify(body) });
}

describe("session routes", () => {
  it("refuses requests without the session header", async () => {
    const fetch = vi.fn();
    const s = createSessionRoutes({ identityUrl: "http://id", app: "restaurant", fetch: fetch as never });
    const res = await s.handle(req("login", {}, {}), "login");
    expect(res.status).toBe(403);
    expect(fetch).not.toHaveBeenCalled();
  });

  it("logs in with the fixed app and moves the refresh token into an httpOnly cookie", async () => {
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      const body = JSON.parse(init.body as string);
      if (url.endsWith("/v1/auth/login")) {
        expect(body).toEqual({ email: "o@r.in", password: "pw", app: "restaurant" });
        return json(200, { status: "totp_required", mfa_token: "m1" });
      }
      expect(url).toBe("http://id/v1/auth/totp/verify");
      expect(body).toEqual({ mfa_token: "m1", code: "123456" });
      return json(200, { status: "ok", tokens });
    });
    const s = createSessionRoutes({ identityUrl: "http://id", app: "restaurant", fetch: fetch as never });

    // The page can't pick a different app.
    const first = await s.handle(req("login", { email: "o@r.in", password: "pw", app: "admin" }), "login");
    expect(await first.json()).toEqual({ status: "totp_required", mfa_token: "m1" });

    const res = await s.handle(req("totp-verify", { mfa_token: "m1", code: "123456" }), "totp-verify");
    const body = await res.json();
    expect(body.tokens.access_token).toBe("at");
    expect(body.tokens.refresh_token).toBeUndefined();
    const cookie = res.headers.get("Set-Cookie") ?? "";
    expect(cookie).toContain("fd_restaurant_refresh=rt-secret");
    expect(cookie).toContain("HttpOnly");
    expect(cookie).toContain("SameSite=Strict");
    expect(cookie).toContain("Secure");
    expect(cookie).toContain("Path=/api/session");
  });

  it("relays partner sign-up only where it is switched on", async () => {
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      expect(url).toBe("http://id/v1/auth/partner/signup");
      expect(JSON.parse(init.body as string)).toEqual({ email: "m@k.in", full_name: "Mita", password: "long password!", date_of_birth: "1990-01-01" });
      expect((init.headers as Record<string, string>)["X-Forwarded-For"]).toBe("1.2.3.4");
      return json(201, { status: "created" });
    });
    const body = { email: "m@k.in", full_name: "Mita", password: "long password!", date_of_birth: "1990-01-01", app: "admin" };
    const admin = createSessionRoutes({ identityUrl: "http://id", app: "admin", fetch: fetch as never });
    expect((await admin.handle(req("partner-signup", body), "partner-signup")).status).toBe(404);
    const rest = createSessionRoutes({ identityUrl: "http://id", app: "restaurant", partnerSignup: true, fetch: fetch as never });
    const res = await rest.handle(req("partner-signup", body, { "X-FD-Session": "1", "X-Forwarded-For": "1.2.3.4" }), "partner-signup");
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ status: "created" });
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("logs customers in by phone code, and only on the customer site", async () => {
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      const body = JSON.parse(init.body as string);
      expect((init.headers as Record<string, string>)["X-Forwarded-For"]).toBe("1.2.3.4");
      if (url.endsWith("/v1/auth/otp/request")) {
        expect(body).toEqual({ phone: "9830012345", app: "customer" });
        return new Response(null, { status: 204 });
      }
      expect(url).toBe("http://id/v1/auth/otp/verify");
      expect(body).toEqual({ phone: "9830012345", app: "customer", code: "123456" });
      return json(200, { status: "ok", tokens });
    });
    const head = { "X-FD-Session": "1", "X-Forwarded-For": "1.2.3.4" };
    const site = createSessionRoutes({ identityUrl: "http://id", app: "customer", fetch: fetch as never });
    expect((await site.handle(req("otp-request", { phone: "9830012345", app: "rider" }, head), "otp-request")).status).toBe(200);
    const res = await site.handle(req("otp-verify", { phone: "9830012345", code: "123456" }, head), "otp-verify");
    expect((await res.json()).tokens.refresh_token).toBeUndefined();
    expect(res.headers.get("Set-Cookie")).toContain("fd_customer_refresh=rt-secret");

    expect((await site.handle(req("login", {}, head), "login")).status).toBe(404);
    const admin = createSessionRoutes({ identityUrl: "http://id", app: "admin", fetch: fetch as never });
    expect((await admin.handle(req("otp-verify", {}, head), "otp-verify")).status).toBe(404);
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it("answers a refresh without a cookie as signed out, without calling identity", async () => {
    const s = createSessionRoutes({ identityUrl: "http://id", app: "restaurant", fetch: () => Promise.reject(new Error("called identity")) });
    const res = await s.handle(new Request("http://app/api/session/refresh", { method: "POST", headers: { "X-FD-Session": "1" } }), "refresh");
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ status: "signed_out" });
  });

  it("refreshes from the cookie and clears it when identity says no", async () => {
    let ok = true;
    const fetch = vi.fn(async (_url: string, init: RequestInit) => {
      expect(JSON.parse(init.body as string)).toEqual({ refresh_token: "rt-secret" });
      return ok ? json(200, { status: "ok", tokens: { ...tokens, refresh_token: "rt-2" } }) : json(401, { error: { code: "unauthenticated", message: "" } });
    });
    const s = createSessionRoutes({ identityUrl: "http://id", app: "restaurant", fetch: fetch as never });
    const withCookie = () =>
      new Request("http://app/api/session/refresh", { method: "POST", headers: { "X-FD-Session": "1", cookie: "other=1; fd_restaurant_refresh=rt-secret" } });

    const res = await s.handle(withCookie(), "refresh");
    expect(res.status).toBe(200);
    expect(res.headers.get("Set-Cookie")).toContain("fd_restaurant_refresh=rt-2");

    ok = false;
    const dead = await s.handle(withCookie(), "refresh");
    expect(dead.status).toBe(401);
    expect(dead.headers.get("Set-Cookie")).toContain("Expires=Thu, 01 Jan 1970");
  });

  it("logs out at identity and clears the cookie", async () => {
    const fetch = vi.fn(async () => new Response(null, { status: 204 }));
    const s = createSessionRoutes({ identityUrl: "http://id", app: "admin", fetch: fetch as never });
    const res = await s.handle(
      new Request("http://app/api/session/logout", { method: "POST", headers: { "X-FD-Session": "1", cookie: "fd_admin_refresh=x" } }),
      "logout",
    );
    expect(res.status).toBe(204);
    expect(fetch).toHaveBeenCalledWith("http://id/v1/auth/logout", expect.anything());
    expect(res.headers.get("Set-Cookie")).toContain("fd_admin_refresh=;");
  });
});
