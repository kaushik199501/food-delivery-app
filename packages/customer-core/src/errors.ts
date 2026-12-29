import type { MessageKey } from "@fd/i18n";

type ErrorBody = { error?: { code?: string; message?: string } } | undefined;

/** Maps API error codes to friendly, translated messages. */
export function errorKey(body: unknown): MessageKey {
  const code = (body as ErrorBody)?.error?.code;
  switch (code) {
    case "invalid_code":
    case "too_many_attempts":
      return "auth.otp.wrong";
    case "underage":
      return "auth.signup.underage";
    case "resend_too_soon":
    case "rate_limited":
      return "auth.tooMany";
    case "invalid_request":
      return "auth.phone.invalid";
    case "not_registered":
      return "auth.notRegistered";
    case "account_disabled":
      return "auth.disabled";
    case "not_serviceable":
      return "restaurant.notServiceable";
    case "restaurant_closed":
      return "cart.restaurantClosed";
    case "zone_paused":
      return "cart.zonePaused";
    case "options_changed":
      return "cart.optionsChanged";
    case "item_unavailable":
      return "cart.itemUnavailable";
    case "coupon_invalid":
      return "cart.couponInvalid";
    case "wallet_low":
      return "cart.walletLow";
    case "slot_unavailable":
      return "when.gone";
    case "too_late_to_change":
      return "when.locked";
    case "pickup_unavailable":
      return "how.unavailable";
    case "prepay_only":
      return "order.prepayOnly";
    case "group_not_found":
    case "group_over":
      return "group.gone";
    case "group_locked":
      return "group.locked";
    case "group_full":
      return "group.full";
    case "group_too_big":
      return "group.tooBig";
    case "group_not_locked":
    case "group_changed":
      return "group.changed";
    case "plan_changed":
      return "member.err.changed";
    case "plan_not_found":
      return "member.err.gone";
    case "already_renewed":
      return "member.err.renewed";
    case "not_refundable":
      return "member.err.refund";
    case "membership_ended":
      return "member.err.ended";
    case "referral_not_found":
      return "invite.err.unknown";
    case "referral_off":
      return "invite.offTitle";
    case "referral_self":
      return "invite.err.self";
    case "referral_not_new":
      return "invite.err.notNew";
    case "referral_already":
      return "invite.err.already";
    case "gift_not_found":
      return "giftcard.err.unknown";
    case "gift_used":
      return "giftcard.err.used";
    case "gift_cancelled":
      return "giftcard.err.back";
    case "gift_expired":
      return "giftcard.err.expired";
    case "gift_limit":
      return "giftcard.err.limit";
    case "gift_not_refundable":
      return "giftcard.err.refund";
    case "party_off":
      return "party.off";
    case "party_no_delivery":
      return "party.collectOnly";
    case "party_too_soon":
      return "party.err.soon";
    case "party_too_far":
      return "party.err.far";
    case "party_day_full":
      return "party.err.full";
    case "party_too_many":
      return "party.err.many";
    case "party_too_small":
      return "party.err.small";
    case "party_changed":
      return "party.err.changed";
    case "party_pay_all":
      return "party.allRule";
    case "payment_expired":
      return "order.paymentExpired";
    case "not_awaiting_payment":
      return "order.alreadyPaid";
    case "already_tipped":
      return "tip.already";
    case "too_late":
      return "rate.closed";
    default:
      return "common.error";
  }
}
