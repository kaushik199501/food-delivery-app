# Customer website

Everything the customer app does, in a browser: find food, order, pay, follow the rider, get help.
Next.js 16, phone and desktop, in English, Bengali and Hindi.

## Run it

`make demo` at the repo root runs it with everything else. For development, start the backend
(see the root README), then:

```sh
cp apps/web/.env.example apps/web/.env.local
pnpm --filter @fd/web dev            # http://localhost:3002
```

The backend's `.env` must list `http://localhost:3002` in `CORS_ORIGINS`, `REALTIME_CORS_ORIGINS`
and `PAYMENTS_RETURN_ORIGINS` (the example file does).

## Pages

| Address | What | Rendered |
|---|---|---|
| `/` | Restaurants near your spot, dish shortcuts, banners | server |
| `/search` | Dishes and restaurants, with filters | server |
| `/restaurant/<id>/<name>` | Menu, offers, add to cart | server |
| `/restaurant/<id>/reviews` | Ratings and replies | server |
| `/cart` | Cart, address, offers, payment | browser |
| `/orders`, `/orders/<id>` | Past orders, live tracking, delivery code, cancel | browser |
| `/t/<token>` | Tracking page for someone the food was sent to, no login | server |
| `/g/<code>`, `/g/<code>/pay` | Group order: join, add dishes, and the host's checkout (#38) | browser |
| `/orders/<id>/help`, `/rate`, `/chat/<thread>` | Report a problem, rate and tip, chat | browser |
| `/account/…` | Favourites, addresses, wallet, notifications, data and privacy | browser |

## How it works

- **Spot and language** are cookies (`src/lib/spot.ts`, `src/lib/cookies.ts`), so the first page is right.
- **Cart** (`src/lib/cart.ts`) is kept in the browser and needs no login until checkout.
- **Login** uses `@fd/web-auth`: the refresh token stays in an httpOnly cookie, never in the page.
- **Rules** shared with the mobile app come from `@fd/customer-core`. Change them there.
- **Text** is in `packages/i18n`. A page only receives the message groups in `src/lib/messages.ts`,
  so add a new key prefix there too.
- **Look**: tokens at the top of `src/app/globals.css`; fonts are self-hosted.

## Before production

- Set `SITE_URL`, the `NEXT_PUBLIC_*` addresses, `NEXT_PUBLIC_BRAND` and `SESSION_COOKIE_SECURE=true`.
- Set `NEXT_PUBLIC_MAP_TILE_URL` to a paid tile service: OpenStreetMap's own is for development only.
- Terms and privacy policy pages need approved legal text.
- Bengali and Hindi strings are drafts and need a native speaker.

```sh
pnpm --filter @fd/web run typecheck && pnpm --filter @fd/web run lint
pnpm --filter @fd/web run test && pnpm --filter @fd/web run build
```
