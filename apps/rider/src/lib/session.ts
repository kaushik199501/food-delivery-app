import { createApi, type Tokens } from "@fd/api-client";
import * as SecureStore from "expo-secure-store";
import { create } from "zustand";

import { config } from "./config";

const KEY = "session.tokens.v1";

type SessionState = {
  /** false until tokens have been read from secure storage at startup. */
  ready: boolean;
  tokens: Tokens | null;
  load: () => Promise<void>;
  setTokens: (t: Tokens | null) => Promise<void>;
};

// Tokens live in the Android Keystore-backed SecureStore, never in plain storage.
export const useSession = create<SessionState>((set) => ({
  ready: false,
  tokens: null,
  load: async () => {
    try {
      const raw = await SecureStore.getItemAsync(KEY);
      set({ tokens: raw ? (JSON.parse(raw) as Tokens) : null, ready: true });
    } catch {
      set({ tokens: null, ready: true });
    }
  },
  setTokens: async (tokens) => {
    set({ tokens });
    if (tokens) await SecureStore.setItemAsync(KEY, JSON.stringify(tokens));
    else await SecureStore.deleteItemAsync(KEY);
  },
}));

export const api = createApi({
  catalogUrl: config.catalogUrl,
  identityUrl: config.identityUrl,
  ordersUrl: config.ordersUrl,
  dispatchUrl: config.dispatchUrl,
  ledgerUrl: config.ledgerUrl,
  notifyUrl: config.notifyUrl,
  tokens: {
    get: () => useSession.getState().tokens,
    set: (t) => useSession.getState().setTokens(t),
  },
});

export async function logout() {
  // Stop sharing location before the token goes away.
  const { goOffline } = await import("./tracking");
  await goOffline();
  const t = useSession.getState().tokens;
  if (t) {
    // Best effort: the session ends on this phone even if the network call fails.
    api.identity.POST("/v1/auth/logout", { body: { refresh_token: t.refresh_token } }).catch(() => {});
  }
  await useSession.getState().setTokens(null);
}
