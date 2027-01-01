import type { AuditEvent } from "@fd/api-client";

// Plain words for the most common staff changes, so the audit log reads like
// a diary rather than a list of URLs. Anything not listed falls back to the
// method and path.
const RULES: [RegExp, string, string][] = [
  [/^\/v1\/admin\/orders\/[^/]+\/cancel$/, "POST", "Cancelled an order"],
  [/^\/v1\/admin\/orders\/[^/]+\/refund$/, "POST", "Refunded an order"],
  [/^\/v1\/admin\/parties\/[^/]+\/cancel$/, "POST", "Cancelled a party order"],
  [/^\/v1\/admin\/settings\/party$/, "PUT", "Changed party order rules"],
  [/^\/v1\/dispatch\/admin\/orders\/[^/]+\/reassign$/, "POST", "Gave a trip to another rider"],
  [/^\/v1\/admin\/zones\/[^/]+\/incident$/, "PUT", "Changed a zone's incident"],
  [/^\/v1\/admin\/zones/, "", "Changed delivery zones"],
  [/^\/v1\/admin\/staff\/[^/]+\/roles$/, "PUT", "Changed a colleague's areas"],
  [/^\/v1\/admin\/staff$/, "POST", "Added a colleague"],
  [/^\/v1\/admin\/settings\//, "PUT", "Changed settings"],
  [/^\/v1\/admin\/flags\//, "PUT", "Changed a feature flag"],
  [/^\/v1\/admin\/flags\//, "DELETE", "Removed a feature flag"],
  [/^\/v1\/admin\/breaches/, "", "Updated the breach log"],
  [/^\/v1\/dispatch\/admin\/shifts$/, "POST", "Opened rider shifts"],
  [/^\/v1\/dispatch\/admin\/shifts\/[^/]+\/cancel$/, "POST", "Called off a rider shift"],
  [/^\/v1\/dispatch\/admin\/boosts/, "POST", "Switched extra rider pay on"],
  [/^\/v1\/dispatch\/admin\/boosts/, "DELETE", "Switched extra rider pay off"],
  [/^\/v1\/dispatch\/admin\/rider-levels/, "PUT", "Changed the rider level rules"],
  [/^\/v1\/ledger\/admin\/rider-pay$/, "PUT", "Changed rider pay rules"],
  [/^\/v1\/dispatch\/admin\/settings/, "PUT", "Changed dispatch settings"],
  [/^\/v1\/admin\/member-plans/, "", "Changed membership plans"],
  [/^\/v1\/admin\/referrals\/rules$/, "PUT", "Changed invite rules"],
  [/^\/v1\/admin\/referrals\/[^/]+\/allow$/, "POST", "Paid a refused invite"],
  [/^\/v1\/admin\/ads\/rules$/, "PUT", "Changed the rules for ads"],
  [/^\/v1\/admin\/ads\/[^/]+\/decision$/, "POST", "Decided a restaurant's ad"],
  [/^\/v1\/admin\/coupons/, "", "Changed coupons"],
  [/^\/v1\/admin\/banners/, "", "Changed home banners"],
  [/^\/v1\/admin\/applications\/[^/]+\/(approve|reject)/, "POST", "Decided a restaurant sign-up"],
  [/^\/v1\/admin\/tickets\/[^/]+/, "", "Handled a complaint"],
  [/^\/v1\/admin\/reviews/, "", "Moderated a review"],
  [/^\/v1\/admin\/payouts/, "", "Changed payouts"],
  [/^\/v1\/admin\/risk\/accounts\/[^/]+$/, "PUT", "Limited, blocked or cleared a customer"],
  [/^\/v1\/admin\/risk\/[^/]+\/close$/, "POST", "Closed a fraud case"],
  [/^\/v1\/dispatch\/admin\/risk\/riders\/[^/]+$/, "PUT", "Blocked or unblocked a rider"],
  [/^\/v1\/dispatch\/admin\/risk\/[^/]+\/close$/, "POST", "Closed a rider's fraud case"],
  [/^\/v1\/admin\/restaurant-alerts\/[^/]+\/resolve$/, "POST", "Resolved a restaurant alert"],
  [/^\/v1\/admin\/users\/[^/]+\/status$/, "PUT", "Changed an account's status"],
  [/^\/v1\/dispatch\/admin\/riders\/[^/]+\/deposits$/, "POST", "Recorded a rider's cash deposit"],
  [/^\/v1\/(dispatch\/)?admin\/riders/, "", "Changed a rider"],
  [/^\/v1\/restaurants\/[^/]+\/ads/, "", "Changed a restaurant's ad"],
  [/^\/v1\/restaurants\/[^/]+\/menu/, "", "Edited a menu"],
  [/^\/v1\/restaurants\/[^/]+/, "", "Changed a restaurant"],
];

export function describeAudit(e: Pick<AuditEvent, "method" | "path">): string {
  for (const [re, method, text] of RULES) {
    if (re.test(e.path) && (!method || method === e.method)) return text;
  }
  return `${e.method} ${e.path}`;
}
