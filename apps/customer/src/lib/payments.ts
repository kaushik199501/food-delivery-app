import type { Order } from "@fd/api-client";
import * as Linking from "expo-linking";
import * as WebBrowser from "expo-web-browser";

import { config } from "./config";
import { api } from "./session";

export type PayChoice = "online" | "cod" | "wallet";

/** The gateway may hand back a path on the orders service (test gateway) or a full URL. */
export function absoluteUrl(url: string, base: string): string {
  if (/^https?:\/\//i.test(url)) return url;
  return base.replace(/\/+$/, "") + "/" + url.replace(/^\/+/, "");
}

/** "mm:ss" left until `until`, or null once it has passed. */
export function timeLeft(until: string | undefined, now: number): string | null {
  if (!until) return null;
  const s = Math.floor((new Date(until).getTime() - now) / 1000);
  if (!Number.isFinite(s) || s <= 0) return null;
  const m = Math.floor(s / 60);
  return `${m}:${String(s % 60).padStart(2, "0")}`;
}

/** Wallet is offered only when it covers the whole bill. */
export function walletCovers(balance: number | undefined, total: number | undefined): boolean {
  return !!balance && !!total && balance >= total;
}

type ApiErr = { error?: { code?: string } } | undefined;

/**
 * Opens the payment page in an in-app browser and, when it closes, asks the
 * server where the payment stands (the webhook may not have arrived yet).
 * Returns the order as the server now sees it.
 */
export async function payOnline(orderId: string): Promise<{ order?: Order; code?: string }> {
  const returnUrl = Linking.createURL("payment-done");
  const { data, error } = await api.orders.POST("/v1/orders/{id}/pay", {
    params: { path: { id: orderId } },
    body: { return_url: returnUrl },
  });
  if (!data) return { code: (error as ApiErr)?.error?.code ?? "error" };
  await WebBrowser.openAuthSessionAsync(absoluteUrl(data.checkout_url, config.ordersUrl), returnUrl);
  const check = await api.orders.POST("/v1/orders/{id}/payment-check", { params: { path: { id: orderId } } });
  return check.data ? { order: check.data } : { code: "error" };
}

/**
 * Tips the rider after delivery through the payment page, then asks the
 * server whether it went through. Returns the error code, or null when paid
 * or when the customer closed the page (the screen shows what the server says).
 */
export async function tipOnline(orderId: string, amountPaise: number): Promise<string | null> {
  const returnUrl = Linking.createURL("payment-done");
  const { data, error } = await api.orders.POST("/v1/orders/{id}/tip", {
    params: { path: { id: orderId } },
    body: { amount_paise: amountPaise, method: "online", return_url: returnUrl },
  });
  if (!data) return (error as ApiErr)?.error?.code ?? "error";
  if (data.checkout_url) {
    await WebBrowser.openAuthSessionAsync(absoluteUrl(data.checkout_url, config.ordersUrl), returnUrl);
    await api.orders.POST("/v1/orders/{id}/tip-check", { params: { path: { id: orderId } } });
  }
  return null;
}
