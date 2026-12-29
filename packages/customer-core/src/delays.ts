import type { Delays, ZoneInfo } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

type T = (k: MessageKey, v?: Record<string, string | number>) => string;

/** Why deliveries in the customer's area are slower right now, or null. */
export function zoneDelayText(t: T, zone: Pick<ZoneInfo, "delay_minutes" | "delay_reason"> | undefined): string | null {
  if (!zone?.delay_minutes || !zone.delay_reason) return null;
  return t(`delay.zone.${zone.delay_reason}` as MessageKey, { minutes: zone.delay_minutes });
}

/** The lines the cart shows under the ETA when it is longer than usual. */
export function delayTexts(t: T, d: Delays | undefined): string[] {
  if (!d) return [];
  const out: string[] = [];
  if (d.busy_minutes > 0) out.push(t("delay.busy", { minutes: d.busy_minutes }));
  const z = zoneDelayText(t, { delay_minutes: d.zone_minutes, delay_reason: d.zone_reason });
  if (z) out.push(z);
  return out;
}

/** "8:45 pm" in the app's language. */
export function clockTime(locale: string, iso: string): string {
  return new Intl.DateTimeFormat(`${locale}-IN`, { hour: "numeric", minute: "2-digit" }).format(new Date(iso));
}
