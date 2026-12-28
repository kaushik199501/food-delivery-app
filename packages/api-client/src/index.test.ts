import { describe, expect, it, vi } from "vitest";

import { createApi, type Tokens, type TokenStore } from "./index";

function tokens(access: string, refresh: string): Tokens {
  return {
    access_token: access,
    access_expires_at: "2027-01-01T00:00:00Z",
    refresh_token: refresh,
    refresh_expires_at: "2027-02-01T00:00:00Z",
    user: { id: "00000000-0000-0000-0000-000000000001", full_name: "Test", roles: [{ name: "customer" }] },
  };
}

function memoryStore(initial: Tokens | null): TokenStore & { value: Tokens | null } {
  return {
    value: initial,
    get() {
      return this.value;
    },
    set(t) {
      this.value = t;
    },
  };
}

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

describe("createApi", () => {
  it("sends the access token and returns typed data", async () => {
    const fetch = vi.fn(async (req: Request) => {
      expect(req.headers.get("Authorization")).toBe("Bearer a1");
      expect(new URL(req.url).searchParams.get("lat")).toBe("22.55");
      return json(200, { restaurants: [] });
    });
    const api = createApi({ catalogUrl: "http://c", identityUrl: "http://i", ordersUrl: "http://o", dispatchUrl: "http://d", ledgerUrl: "http://l", notifyUrl: "http://n", tokens: memoryStore(tokens("a1", "r1")), fetch: fetch as never });
    const { data } = await api.catalog.GET("/v1/restaurants", { params: { query: { lat: 22.55, lng: 88.35 } } });
    expect(data?.restaurants).toEqual([]);
  });

  it("refreshes once on 401 for parallel requests, then retries", async () => {
    let refreshCalls = 0;
    const fetch = vi.fn(async (input: Request | string, init?: RequestInit) => {
      const req = typeof input === "string" ? new Request(input, init) : input;
      if (req.url.endsWith("/v1/auth/refresh")) {
        refreshCalls++;
        expect(await req.json()).toEqual({ refresh_token: "r1" });
        return json(200, { status: "ok", tokens: tokens("a2", "r2") });
      }
      return req.headers.get("Authorization") === "Bearer a2"
        ? json(200, { full_name: "Test", id: "x", roles: [] })
        : json(401, { error: { code: "unauthenticated", message: "expired" } });
    });
    const store = memoryStore(tokens("a1", "r1"));
    const api = createApi({ catalogUrl: "http://c", identityUrl: "http://i", ordersUrl: "http://o", dispatchUrl: "http://d", ledgerUrl: "http://l", notifyUrl: "http://n", tokens: store, fetch: fetch as never });

    const [a, b] = await Promise.all([api.identity.GET("/v1/me"), api.identity.GET("/v1/me")]);
    expect(a.response.status).toBe(200);
    expect(b.response.status).toBe(200);
    expect(refreshCalls).toBe(1);
    expect(store.value?.refresh_token).toBe("r2");
  });

  it("logs out when the refresh token is rejected", async () => {
    const onLoggedOut = vi.fn();
    const fetch = vi.fn(async () => json(401, { error: { code: "invalid_token", message: "x" } }));
    const store = memoryStore(tokens("a1", "r1"));
    const api = createApi({ catalogUrl: "http://c", identityUrl: "http://i", ordersUrl: "http://o", dispatchUrl: "http://d", ledgerUrl: "http://l", notifyUrl: "http://n", tokens: store, onLoggedOut, fetch: fetch as never });

    const { response } = await api.identity.GET("/v1/me");
    expect(response.status).toBe(401);
    expect(store.value).toBeNull();
    expect(onLoggedOut).toHaveBeenCalledOnce();
  });

  it("does not retry auth endpoints", async () => {
    const fetch = vi.fn(async () => json(401, { error: { code: "invalid_code", message: "x" } }));
    const api = createApi({ catalogUrl: "http://c", identityUrl: "http://i", ordersUrl: "http://o", dispatchUrl: "http://d", ledgerUrl: "http://l", notifyUrl: "http://n", tokens: memoryStore(tokens("a1", "r1")), fetch: fetch as never });
    await api.identity.POST("/v1/auth/otp/verify", { body: { phone: "9830012345", code: "1", app: "customer" } });
    expect(fetch).toHaveBeenCalledTimes(1);
  });

  it("uses a custom refresh (web cookie flow) when given one", async () => {
    const store = memoryStore(tokens("old", ""));
    const refresh = vi.fn(async () => tokens("new", ""));
    const fetch = vi.fn(async (req: Request) =>
      req.headers.get("Authorization") === "Bearer new" ? json(200, { orders: [] }) : json(401, { error: { code: "unauthenticated", message: "" } }),
    );
    const api = createApi({ catalogUrl: "http://c", identityUrl: "http://i", ordersUrl: "http://o", dispatchUrl: "http://d", ledgerUrl: "http://l", notifyUrl: "http://n", tokens: store, refresh, fetch: fetch as never });
    const { data } = await api.orders.GET("/v1/orders", {});
    expect(data).toEqual({ orders: [] });
    expect(refresh).toHaveBeenCalledOnce();
    expect(store.value?.access_token).toBe("new");
    // No call went to identity's refresh endpoint.
    expect(fetch.mock.calls.every(([r]) => !(r as Request).url.includes("/v1/auth/refresh"))).toBe(true);
  });
});
