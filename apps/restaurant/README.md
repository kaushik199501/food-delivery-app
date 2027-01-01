# Restaurant dashboard

The web screen a restaurant keeps open in the kitchen: new orders ring, one tap
accepts them, and the menu page switches sold-out dishes off. Next.js 16, English,
Bengali and Hindi.

## Run it

Start the backend first (`make up migrate seed`, then the services; see the root
README). Then:

```sh
cp apps/restaurant/.env.example apps/restaurant/.env.local
pnpm --filter @fd/restaurant dev            # http://localhost:3000
```

The backend's `.env` must list the dashboard in `CORS_ORIGINS` and
`REALTIME_CORS_ORIGINS` (the example file already has `http://localhost:3000`).

## Log in

Create a restaurant owner (or staff) account for one of the seeded restaurants:

```sh
set -a && . ./.env && set +a
IDCTL_PASSWORD='choose-12+-chars' go -C backend run ./cmd/idctl create-staff \
  -email owner@example.in -name "Owner" -role restaurant_owner -scope <restaurant id>
```

The first login shows a QR code: scan it with Google Authenticator (or any TOTP app)
and type the 6-digit code. Later logins ask for the code only. The session survives
page reloads for 30 days through an httpOnly cookie.

## Screens

- **List your restaurant** (`/join`) and the sign-up form (`/onboarding`): a new partner creates a
  login, then fills in 5 steps (restaurant and map pin, FSSAI and PAN, bank, documents, agreement),
  saved as they go. They see when it's being checked, what to fix if our team asks, and an
  **Open my dashboard** button once approved.

- **Orders**: New, Preparing and Ready columns. Pick a prep time and tap Accept, or
  "Can't take it" with a reason. Tap "Food is ready" when it's packed. When the rider
  arrives, type the 4-digit code from their phone and tap Hand over. Turn on sound once
  per visit (browsers block audio until you tap).
- **Menu**: search dishes, switch any dish to Out of stock and back. Owners and managers also add, rename,
  reorder and delete sections, and add or edit dishes in a side panel: name, description, veg or
  non-veg, egg, spice, allergens, diets and calories (#39), serving times, sizes (half / full), add-on groups (required or
  optional, "pick up to N") and a photo. Problems show next to the field in plain words.
- **Hours**: your opening times for each day, up to 3 periods a day (a period can run past
  midnight). Copy Monday to every day, or set open 24 hours. Outside these hours customers see
  "Closed now · Opens at …" and can only order for a later time; the top bar shows a banner.
  **Pickup at the counter** (#36) is switched on or off here too.
- **Order cards** (#35 to #37) show the promised time, "Customer collects" and "keep the bill out of the bag". For pickup, type the
  customer's code to finish the order.
- **Party orders** (#43, `src/app/(dash)/parties/`): answer requests with your own price, see booked days, and (owners) switch party orders on.
  Booked ones join the orders board three hours before, already accepted.
- **Reviews** (#28): the rating, how the stars spread, and every rating (food stars and tags;
  reviews being checked or hidden say so). **Reply** posts a public answer under the review;
  replies with phone numbers, links or rude words are refused.
- **Orders board and missed orders** (#29): new orders count down to the auto-reject ("Accept
  within 8 min or it's cancelled"; the admin sets the time). An order nobody accepts is
  cancelled and the customer refunded. The header warns after a couple of misses and explains
  it when we pause the restaurant; switch **Taking orders** back on when someone is watching.
  On tablets the board shows two columns upright and three on its side, with bigger buttons.
- **Offers** (#45, owners only, `src/app/(dash)/offers/`): make a discount your outlet pays for, starting from a goal; see orders, food sold,
  cost and new customers for each; pause it or move its last day. The rules are in `src/lib/offers.ts`.
- **Ads** (#46, owners only, `src/app/(dash)/ads/`): pay per tap for a place marked "Ad" on home and in search. Set the most for a tap, a budget a day
  and dates; pause, change or end it; see views, paid taps, spend, orders and food sold for 30 days.
- **Insights** (#47, owners and managers, `src/app/(dash)/insights/`): from menu visit to cart to order, new and returning customers, the week by hour,
  best and least sold dishes, and an anonymous comparison with restaurants nearby, over 30 or 90 days. The sums are in `src/lib/insights.ts`.
- **Till (POS)** (#48, owners only, `src/app/(dash)/pos/`): make and remove keys for billing software, set where orders are sent, send a test and see the last 20
  messages. For the billing company: [`docs/pos-api.md`](../../docs/pos-api.md).
- **Team** (#44, owners only, `src/app/(dash)/team/`): invite people with a link, pick **Kitchen** or **Manager** for each outlet,
  remove them, and add another outlet. The invited person opens `/invite`. Who sees which page is `PAGE_ACCESS` in `src/lib/board.ts`.
- **Several outlets** (#44): the menu at the top left switches between them.
- **Sales** (#29, owners and managers, `src/app/(dash)/sales/page.tsx`): last 7 or 30 days: sales after
  your own offers, delivered orders, average order, rating, rejection rate, time to accept and to
  cook, sales by day, orders by hour (your rush) and best sellers.
  With several outlets, **All outlets** adds them up.
- **Complaints** (#27): what customers reported about your orders (dishes, note, photos), what
  they got back and what comes off your next payout. Ones waiting for your answer are first:
  **Accept**, or **Dispute** with a reason and our support team decides.
- **Payouts** (owners only): the next Monday payout so far (food sold, commission and its GST,
  failed-order payments and penalties, TDS, what reaches the bank), warnings when no bank account or
  PAN is on file, and every past payout with its status, bank reference, commission invoice (PDF) and
  the orders behind it (CSV).
- **Taking orders** switch in the top bar pauses the restaurant for customers.
- **Kitchen speed** next to it: "Busy: +10/20/30 min for an hour" keeps orders coming but tells customers food takes longer (`src/components/BusyControl.tsx`); a banner shows until when.

## Code

- `src/lib/board.ts`: pure board logic (columns, lateness, optimistic moves), unit tested.
- `src/lib/session.tsx`: login state on top of `@fd/web-auth`; refreshes a minute
  before the access token expires.
- `src/lib/realtime.ts`: Socket.IO connection; any order update refetches the board.
- `src/app/api/session/[action]/route.ts`: the only server code (login and cookie).

```sh
pnpm --filter @fd/restaurant run typecheck && pnpm --filter @fd/restaurant run lint
pnpm --filter @fd/restaurant run test && pnpm --filter @fd/restaurant run build
```
