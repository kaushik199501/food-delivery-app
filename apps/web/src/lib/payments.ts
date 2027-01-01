"use client";

import type { Api } from "@fd/api-client";
import { absoluteUrl } from "@fd/customer-core/payments";

import { config } from "./config";
import { fail } from "./place";

/**
 * Leaves for the payment page. It sends the browser back to `returnTo`, which
 * then asks our server how the payment went: the address alone proves nothing.
 */
export async function goPay(api: Api, orderId: string): Promise<void> {
  const { data, error } = await api.orders.POST("/v1/orders/{id}/pay", {
    params: { path: { id: orderId } },
    body: { return_url: `${window.location.origin}/orders/${orderId}?paid=1` },
  });
  if (!data) fail(error);
  leave(data.checkout_url, `/orders/${orderId}`);
}

/** The same for a tip after delivery. Resolves true when a page is opening, false when it's already paid. */
export async function goTip(api: Api, orderId: string, amountPaise: number, method: "online" | "wallet"): Promise<boolean> {
  const { data, error } = await api.orders.POST("/v1/orders/{id}/tip", {
    params: { path: { id: orderId } },
    body: { amount_paise: amountPaise, method, ...(method === "online" ? { return_url: `${window.location.origin}/orders/${orderId}/rate?tip=1` } : {}) },
  });
  if (!data) fail(error);
  if (!data.checkout_url) return false;
  leave(data.checkout_url, `/orders/${orderId}/rate`);
  return true;
}

/** Opens the payment page. If the visitor comes Back, the browser may show this page frozen as it was: reload the order instead. */
export function leave(checkoutUrl: string, back: string) {
  window.addEventListener("pageshow", (e) => e.persisted && window.location.replace(back), { once: true });
  window.location.assign(absoluteUrl(checkoutUrl, config.ordersUrl));
}

/** Random id. randomUUID needs https; getRandomValues works on a plain-http LAN address too. */
export function newKey(): string {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, "0")).join("");
}
