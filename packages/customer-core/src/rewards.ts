import type { GiftCard, Referral, ReferralRules } from "@fd/api-client";
import { formatMoney, type Locale, type MessageKey } from "@fd/i18n/format";

type Translate = (key: MessageKey, vars?: Record<string, string | number>) => string;

// ---------- invites (#41) ----------

/** The message a customer sends with their code. */
export const inviteText = (t: Translate, locale: Locale, r: Referral): string =>
  t("invite.shareText", { amount: formatMoney(locale, r.rules.friend_paise), code: r.code, url: r.url });

/** How one friend's invite stands, for the person who invited them. */
export function friendKey(f: Referral["friends"][number]): MessageKey {
  return f.status === "rewarded" && f.reward_paise === 0 ? "invite.overLimit" : `invite.status.${f.status}`;
}

/** The numbers in the invite texts. */
export const inviteVars = (locale: Locale, r: ReferralRules) => ({
  friend: formatMoney(locale, r.friend_paise),
  amount: formatMoney(locale, r.friend_paise),
  you: formatMoney(locale, r.referrer_paise),
  min: formatMoney(locale, r.min_order_paise),
  days: r.valid_days,
  limit: r.monthly_limit,
});

// ---------- gift cards (#42) ----------

export const GIFT_AMOUNTS = [25000, 50000, 100000, 200000];
export const GIFT_MIN = 10000;
export const GIFT_MAX = 1000000;

/** The amount typed, in paise, or null when a card can't be that much. */
export function giftAmount(typed: string): number | null {
  const s = typed.replace(/[,\s₹]/g, "");
  if (!/^\d{1,6}$/.test(s)) return null;
  const paise = Number(s) * 100;
  return paise >= GIFT_MIN && paise <= GIFT_MAX ? paise : null;
}

/** The code inside whatever was pasted: a link, or a code with spaces or dashes. Null when there is none. */
export function giftCode(pasted: string): string | null {
  const code = (pasted.includes("#") ? pasted.slice(pasted.lastIndexOf("#") + 1) : pasted).replace(/[\s-]/g, "").toUpperCase();
  return /^[A-Z0-9]{16}$/.test(code) ? code : null;
}

/** ABCD EFGH JKMN PQRT: easier to read out. */
export const spacedCode = (code: string): string => code.replace(/(.{4})(?=.)/g, "$1 ");

/** The message that carries a card to its owner. */
export function giftText(t: Translate, locale: Locale, c: GiftCard): string {
  const vars = { amount: formatMoney(locale, c.amount_paise), url: c.url ?? "" };
  return c.to_name ? t("giftcard.sendText", { ...vars, name: c.to_name }) : t("giftcard.sendTextPlain", vars);
}
