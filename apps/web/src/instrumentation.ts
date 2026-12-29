// Server error reporting (#31). Off unless SENTRY_DSN is set at run time.
import * as Sentry from "@sentry/nextjs";

export function register() {
  const dsn = process.env.SENTRY_DSN;
  if (!dsn) return;
  Sentry.init({ dsn, environment: process.env.APP_ENV ?? "production", dataCollection: { userInfo: false, cookies: false, httpHeaders: false, httpBodies: [], urlQueryParams: false }, tracesSampleRate: 0 });
}

export const onRequestError = Sentry.captureRequestError;
