// Browser error reporting (#31). Off unless NEXT_PUBLIC_SENTRY_DSN is set at
// build time. Errors only: no session replay, no performance tracing, no
// personal data (Kaushik's legal rules).
import * as Sentry from "@sentry/nextjs";

const dsn = process.env.NEXT_PUBLIC_SENTRY_DSN;
if (dsn) {
  Sentry.init({
    dsn,
    environment: process.env.NEXT_PUBLIC_APP_ENV ?? "production",
    dataCollection: { userInfo: false, cookies: false, httpHeaders: false, httpBodies: [], urlQueryParams: false },
    tracesSampleRate: 0,
    integrations: (defaults) => defaults.filter((i) => i.name !== "Replay" && i.name !== "BrowserTracing"),
  });
}
