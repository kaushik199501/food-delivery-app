import type { Order, OrderStatus } from "@fd/api-client";
import type { Locale, MessageKey } from "@fd/i18n/format";

import { cleanPhone, isValidPhone } from "./validation";

// Orders for a later slot, pickup at the counter and orders for someone else.

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string;
export type OrderSlot = { start: string; end: string };

const SLOT_MS = 30 * 60_000;
const IST = "Asia/Kolkata";
const tag = (l: Locale) => `${l}-IN`;

/** The Kolkata calendar day of a time, as YYYY-MM-DD. */
function dayKey(at: Date): string {
  return new Intl.DateTimeFormat("en-CA", { timeZone: IST }).format(at);
}

function dayName(t: Translate, locale: Locale, at: Date, now: Date): string {
  if (dayKey(at) === dayKey(now)) return t("when.today");
  if (dayKey(at) === dayKey(new Date(now.getTime() + 86_400_000))) return t("when.tomorrow");
  return new Intl.DateTimeFormat(tag(locale), { weekday: "long", timeZone: IST }).format(at);
}

const clock = (locale: Locale, at: Date) => new Intl.DateTimeFormat(tag(locale), { hour: "numeric", minute: "2-digit", timeZone: IST }).format(at);

/** "7:00 pm to 7:30 pm" as two times. */
export function slotTimes(locale: Locale, start: string): { from: string; to: string } {
  const at = new Date(start);
  return { from: clock(locale, at), to: clock(locale, new Date(at.getTime() + SLOT_MS)) };
}

/** "Today, 7:00 pm to 7:30 pm". */
export function slotText(t: Translate, locale: Locale, start: string, now = new Date()): string {
  return t("when.slot", { day: dayName(t, locale, new Date(start), now), ...slotTimes(locale, start) });
}

export type SlotDay = { key: string; name: string; slots: { start: string; label: string }[] };

/** Slots grouped by day, for a day picker with times under it. */
export function slotDays(t: Translate, locale: Locale, slots: OrderSlot[], now = new Date()): SlotDay[] {
  const days: SlotDay[] = [];
  for (const s of slots) {
    const at = new Date(s.start);
    const key = dayKey(at);
    let day = days.at(-1);
    if (day?.key !== key) days.push((day = { key, name: dayName(t, locale, at, now), slots: [] }));
    const { from, to } = slotTimes(locale, s.start);
    day!.slots.push({ start: s.start, label: `${from} – ${to}` });
  }
  return days;
}

type Kind = Pick<Order, "fulfilment" | "scheduled_for" | "party_id">;

/** The steps shown on the order page, for this kind of order. */
export function stepsOf(o: Kind): OrderStatus[] {
  const steps: OrderStatus[] = o.fulfilment !== "delivery" ? ["placed", "accepted", "ready", "delivered"] : ["placed", "accepted", "ready", "picked_up", "delivered"];
  if (o.party_id) return steps.slice(1); // it was agreed long before it reached the kitchen
  return o.scheduled_for ? ["scheduled", ...steps] : steps;
}

const STATUS: Record<OrderStatus, MessageKey> = {
  awaiting_payment: "order.awaitingPayment",
  scheduled: "order.scheduled",
  placed: "order.waiting",
  accepted: "order.preparing",
  ready: "order.ready",
  picked_up: "order.pickedUp",
  delivered: "order.delivered",
  rejected: "order.rejected",
  cancelled: "order.cancelled",
};
const PICKUP: Partial<Record<OrderStatus, MessageKey>> = { ready: "order.readyToCollect", delivered: "order.collected" };

/** The headline for an order's status. */
export function statusKey(s: OrderStatus, fulfilment?: Order["fulfilment"]): MessageKey {
  if (fulfilment === "restaurant" && s === "ready") return "party.onWay";
  return (fulfilment === "pickup" && PICKUP[s]) || STATUS[s];
}

/** The same status as a line in the list of steps. */
export function stepKey(s: OrderStatus, fulfilment?: Order["fulfilment"]): MessageKey {
  if (s === "placed") return "order.placed";
  if (s === "accepted") return "order.accepted";
  return statusKey(s, fulfilment);
}

export const isOpenStatus = (s: OrderStatus) => s !== "delivered" && s !== "rejected" && s !== "cancelled";

/** A rider can be on the map: never on pickup orders, or on parties the restaurant brings. */
export const hasRider = (o: Pick<Order, "status" | "fulfilment">) => o.fulfilment === "delivery" && (o.status === "accepted" || o.status === "ready" || o.status === "picked_up");

/** Directions in whichever maps app the person has. */
export function directionsUrl(lat: number, lng: number): string {
  return `https://www.google.com/maps/dir/?api=1&destination=${lat},${lng}`;
}

export type GiftForm = { name: string; phone: string; message: string; hideBill: boolean };
export const EMPTY_GIFT: GiftForm = { name: "", phone: "", message: "", hideBill: false };

/** What's missing from the receiver's details; empty when all is well. */
export function giftProblems(g: GiftForm): { name?: MessageKey; phone?: MessageKey } {
  return {
    ...(g.name.trim() ? {} : { name: "gift.nameNeeded" as const }),
    ...(isValidPhone(cleanPhone(g.phone)) ? {} : { phone: "gift.phoneNeeded" as const }),
  };
}

export function toReceiver(g: GiftForm) {
  return { name: g.name.trim(), phone: cleanPhone(g.phone), message: g.message.trim(), hide_bill: g.hideBill };
}
