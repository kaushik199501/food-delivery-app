import { expect, it } from "vitest";

import { fromRules, toRules } from "./referralRules";

it("keeps the rules through the form", () => {
  const rules = { enabled: true, friend_paise: 7550, referrer_paise: 0, min_order_paise: 19900, valid_days: 30, monthly_limit: 10 };
  expect(toRules(fromRules(rules))).toEqual(rules);
  expect(toRules({ ...fromRules(rules), friend: "" }).friend_paise).toBe(0);
});
