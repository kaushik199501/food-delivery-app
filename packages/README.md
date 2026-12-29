# Shared packages

TypeScript source packages used by every app (no build step: Expo and Next.js
compile them directly).

| Package           | What |
|-------------------|------|
| `@fd/api-client`  | Typed clients for the backend, generated from `backend/api/*.yaml` with openapi-typescript + openapi-fetch. Adds the access token to every call and refreshes it once on a 401. Run `pnpm generate` after changing a spec. |
| `@fd/i18n`        | UI strings in English, Bengali and Hindi; `formatMoney` (paise to ₹ with Indian grouping), `formatDistance`, `pickLocale`. Tests fail if a language is missing a key or a placeholder. |
| `@fd/customer-core` | Rules the customer app and website share: cart lines and choices, search filters, order steps, payment and help helpers. Plain TypeScript, no React. |
| `@fd/web-auth`    | Login for the web apps: the `/api/session/*` route (refresh token in an httpOnly cookie) and the browser client. |
| `@fd/config`      | Shared `tsconfig.base.json` and ESLint config. |

The Bengali and Hindi strings are first drafts and need a native speaker's review before launch.
