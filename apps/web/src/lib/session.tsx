"use client";

import { createApi, type Api, type Tokens } from "@fd/api-client";
import { createWebSession, type WebSession } from "@fd/web-auth/client";
import { useQueryClient } from "@tanstack/react-query";
import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

import { deviceId } from "./device";
import { config } from "./config";

interface SessionValue {
  session: WebSession;
  api: Api;
  tokens: Tokens | null;
  /** false until the first refresh from the cookie has finished. */
  ready: boolean;
  signedIn: boolean;
  logout: () => Promise<void>;
}

const Ctx = createContext<SessionValue | null>(null);

export function SessionProvider({ children }: { children: ReactNode }) {
  const qc = useQueryClient();
  const session = useMemo(() => createWebSession(), []);
  const api = useMemo(
    () =>
      createApi({
        catalogUrl: config.catalogUrl,
        identityUrl: config.identityUrl,
        ordersUrl: config.ordersUrl,
        dispatchUrl: config.dispatchUrl,
        ledgerUrl: config.ledgerUrl,
        notifyUrl: config.notifyUrl,
        tokens: session.store,
        refresh: session.refresh,
        device: deviceId,
      }),
    [session],
  );
  const [tokens, setTokens] = useState<Tokens | null>(null);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    const off = session.subscribe(setTokens);
    // A page load starts with no access token: get one from the cookie.
    void session.refresh().finally(() => setReady(true));
    return () => {
      off();
    };
  }, [session]);

  // Refresh a minute before the access token runs out, so sockets and
  // requests never see an expired one.
  useEffect(() => {
    if (!tokens?.access_expires_at) return;
    const ms = Date.parse(tokens.access_expires_at) - Date.now() - 60_000;
    const t = setTimeout(() => void session.refresh(), Math.max(5_000, ms));
    return () => clearTimeout(t);
  }, [tokens, session]);

  const value = useMemo(
    () => ({
      session,
      api,
      tokens,
      ready,
      signedIn: tokens !== null,
      logout: async () => {
        await session.logout();
        qc.removeQueries({ predicate: (q) => q.meta?.mine === true }); // nothing personal stays behind
      },
    }),
    [session, api, tokens, ready, qc],
  );
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useSession(): SessionValue {
  const v = useContext(Ctx);
  if (!v) throw new Error("useSession outside SessionProvider");
  return v;
}

/** Marks a query's data as personal: dropped from memory on log out. */
export const mine = { mine: true } as const;
