import type { ReferralRules } from "@fd/api-client";

/** The rules as people type them: rupees and whole numbers. */
export type RulesForm = { enabled: boolean; friend: string; referrer: string; minOrder: string; days: string; limit: string };

export const fromRules = (r: ReferralRules): RulesForm => ({
  enabled: r.enabled,
  friend: String(r.friend_paise / 100),
  referrer: String(r.referrer_paise / 100),
  minOrder: String(r.min_order_paise / 100),
  days: String(r.valid_days),
  limit: String(r.monthly_limit),
});

const paise = (s: string) => Math.round(Number(s || 0) * 100);
const whole = (s: string) => Math.round(Number(s || 0));

export const toRules = (f: RulesForm): ReferralRules => ({
  enabled: f.enabled,
  friend_paise: paise(f.friend),
  referrer_paise: paise(f.referrer),
  min_order_paise: paise(f.minOrder),
  valid_days: whole(f.days),
  monthly_limit: whole(f.limit),
});
