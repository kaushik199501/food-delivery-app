import type { MessageKey } from "@fd/i18n";

type ErrorBody = { error?: { code?: string; message?: string } } | undefined;

/** Maps API error codes to friendly, translated messages. */
export function errorKey(body: unknown): MessageKey {
  const code = (body as ErrorBody)?.error?.code;
  switch (code) {
    case "invalid_code":
    case "too_many_attempts":
      return "auth.otp.wrong";
    case "resend_too_soon":
    case "rate_limited":
      return "auth.tooMany";
    case "invalid_request":
      return "auth.phone.invalid";
    case "not_registered":
      return "auth.notRegistered";
    case "account_disabled":
      return "auth.disabled";
    case "offer_gone":
      return "rider.offer.gone";
    case "rider_busy":
      return "rider.offer.busy";
    case "wrong_otp":
      return "rider.trip.wrongOtp";
    case "invalid_transition":
      return "rider.trip.changed";
    default:
      return "common.error";
  }
}
