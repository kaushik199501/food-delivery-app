import type { Api, Consent } from "@fd/api-client";

/** Everything we hold about the person, from each service, as one object (#31). */
export async function collectMyData(api: Api, now = new Date()): Promise<Record<string, unknown>> {
  const [identity, orders, notify, saved] = await Promise.all([
    api.identity.GET("/v1/me/data", {}),
    api.orders.GET("/v1/orders/my-data", {}),
    api.notify.GET("/v1/notify/my-data", {}),
    api.catalog.GET("/v1/favourites/my-data", {}),
  ]);
  if (!identity.data || !orders.data || !notify.data || !saved.data) throw new Error("my-data");
  return { downloaded_at: now.toISOString(), account: identity.data, orders: orders.data, notifications: notify.data, saved: saved.data };
}

export type ConsentLine = { key: "privacy.consentGiven" | "privacy.consentWithdrawn"; purpose: string; at: string };

/** Consent history for the screen: what and when, newest first. */
export function consentLines(list: Consent[]): ConsentLine[] {
  return list.map((c) => ({ key: c.granted ? "privacy.consentGiven" : "privacy.consentWithdrawn", purpose: c.purpose, at: c.at }));
}

/** Why the server refused a deletion, as a message key. */
export function deleteProblem(code: string | undefined): "privacy.deleteOpenOrders" | "privacy.deleteWallet" | "privacy.deleteAskSupport" | "common.error" {
  switch (code) {
    case "open_orders":
      return "privacy.deleteOpenOrders";
    case "wallet_balance":
      return "privacy.deleteWallet";
    case "not_self_serve":
      return "privacy.deleteAskSupport";
    default:
      return "common.error";
  }
}
