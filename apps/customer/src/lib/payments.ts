import type { GiftCard, JoinedMembership, Order, Party } from "@fd/api-client";
import { absoluteUrl } from "@fd/customer-core/payments";
import * as Linking from "expo-linking";
import * as WebBrowser from "expo-web-browser";

import { config } from "./config";
import { api } from "./session";

type ApiErr = { error?: { code?: string } } | undefined;

/**
 * Opens the payment page in an in-app browser and, when it closes, asks the
 * server where the payment stands (the webhook may not have arrived yet).
 * Returns the order as the server now sees it.
 */
export async function payOnline(orderId: string): Promise<{ order?: Order; code?: string }> {
  const back = returnUrl();
  const { data, error } = await api.orders.POST("/v1/orders/{id}/pay", {
    params: { path: { id: orderId } },
    body: { return_url: back },
  });
  if (!data) return { code: (error as ApiErr)?.error?.code ?? "error" };
  await WebBrowser.openAuthSessionAsync(absoluteUrl(data.checkout_url, config.ordersUrl), back);
  const check = await api.orders.POST("/v1/orders/{id}/payment-check", { params: { path: { id: orderId } } });
  return check.data ? { order: check.data } : { code: "error" };
}

/**
 * Tips the rider after delivery through the payment page, then asks the
 * server whether it went through. Returns the error code, or null when paid
 * or when the customer closed the page (the screen shows what the server says).
 */
export async function tipOnline(orderId: string, amountPaise: number): Promise<string | null> {
  const back = returnUrl();
  const { data, error } = await api.orders.POST("/v1/orders/{id}/tip", {
    params: { path: { id: orderId } },
    body: { amount_paise: amountPaise, method: "online", return_url: back },
  });
  if (!data) return (error as ApiErr)?.error?.code ?? "error";
  if (data.checkout_url) {
    await WebBrowser.openAuthSessionAsync(absoluteUrl(data.checkout_url, config.ordersUrl), back);
    await api.orders.POST("/v1/orders/{id}/tip-check", { params: { path: { id: orderId } } });
  }
  return null;
}

/** Where the payment page sends people back to. */
export const returnUrl = () => Linking.createURL("payment-done");

/** Opens the payment page of a membership, then asks the server whether it went through. */
export async function joinOnline(id: string, checkoutUrl: string): Promise<JoinedMembership | undefined> {
  await WebBrowser.openAuthSessionAsync(absoluteUrl(checkoutUrl, config.ordersUrl), returnUrl());
  return (await api.orders.POST("/v1/membership/{id}/check", { params: { path: { id } } })).data;
}

/** The same for a gift card. */
export async function buyGiftOnline(id: string, checkoutUrl: string): Promise<GiftCard | undefined> {
  await WebBrowser.openAuthSessionAsync(absoluteUrl(checkoutUrl, config.ordersUrl), returnUrl());
  return (await api.orders.POST("/v1/gift-cards/{id}/check", { params: { path: { id } } })).data;
}

/** The same for a party order's deposit or balance. */
export async function payPartyOnline(id: string, checkoutUrl: string): Promise<Party | undefined> {
  await WebBrowser.openAuthSessionAsync(absoluteUrl(checkoutUrl, config.ordersUrl), returnUrl());
  return (await api.orders.POST("/v1/parties/{id}/check", { params: { path: { id } } })).data;
}
