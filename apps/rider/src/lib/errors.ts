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
    case "kyc_needed":
      return "rider.docs.needHint";
    case "kyc_done":
      return "rider.docs.changeHint";
    case "kyc_unavailable":
      return "rider.docs.unavailable";
    case "too_far":
      return "rider.door.tooFar";
    case "not_picked_up":
      return "rider.door.notPicked";
    case "wait_more":
      return "rider.door.waitMore";
    case "invalid_photo":
      return "rider.door.badPhoto";
    case "shift_full":
      return "rider.shifts.err.full";
    case "shift_closed":
    case "other_zone":
      return "rider.shifts.err.closed";
    case "shift_clash":
      return "rider.shifts.err.clash";
    case "shift_too_late":
      return "rider.shifts.err.late";
    case "fake_location":
      return "rider.fakeGps";
    case "bank_refused":
      return "rider.pay.err.refused";
    case "no_bank":
      return "rider.pay.not.no_bank";
    case "day_limit":
      return "rider.pay.not.day_limit";
    case "too_much":
    case "too_little":
    case "advance_unavailable":
      return "rider.pay.err.changed";
    case "trip_over":
      return "rider.trip.changed";
    default:
      return "common.error";
  }
}
