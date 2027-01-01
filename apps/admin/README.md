# Admin panel

The operations team's web screen: every order, restaurant, rider and user, plus the
business rules that change without a deploy. Next.js 16 with Refine (headless:
`@refinedev/core` for data, lists and routing; our own plain CSS). Runs on :3001.

## Run it

Start the backend first (see the root README), then:

```sh
cp apps/admin/.env.example apps/admin/.env.local
pnpm --filter @fd/admin dev            # http://localhost:3001
```

The backend `.env` must list `http://localhost:3001` in `CORS_ORIGINS` (the example does).

## Log in

```sh
set -a && . ./.env && set +a
IDCTL_PASSWORD='choose-12+-chars' go -C backend run ./cmd/idctl create-staff -email you@example.in -name "Your Name" -role admin
```

The first login shows a QR code for an authenticator app; later logins ask for the 6-digit code.
Admins see everything. Other staff get in too and see only their areas (#30): `staff_ops`
(live map, orders, riders, zones), `staff_support` (orders, refunds, complaints, reviews, chats,
customers), `staff_catalog` (restaurants, sign-ups, menus, banners), `staff_finance` (payments,
payouts, rider cash) and `staff_marketing` (coupons, ads, banners, messages). Admins add colleagues
in **Staff**; `idctl create-staff -role staff_support` works too.

## Screens

- **Orders**: newest first, refreshed every 15 s. Filter by status or type an order code. Open one
  for items, bill, address, rider and the full status timeline.
- **Restaurants**: search by name or area; pause or resume taking orders from the list. Open one to
  see its menu and switch dishes in or out of stock.
- **Riders**: four tabs. **Riders** lists every rider with document status (and which check failed),
  vehicle, zone, online or on a trip, and cash held; **Record deposit** (cash at the hub or UPI
  reference) lowers it at once. **SOS** shows open alerts (also as a red banner on every tab),
  refreshed every 10 s, with a Maps link; close one with a note of what was done. **Bonuses**: daily
  trip targets for all zones or one, with dates; stop or start with one click. **Logins** is the
  account list below.
- **Settings → Rider cash, closed doors and insurance**: cash limit, how long to wait and how many
  calls before a closed door, distances, insurer and cover amounts shown to riders.
- **Riders → Logins** and **All users**: search by name, phone or email, filter by role, disable or re-enable an
  account (a disabled account can't log in; the confirm step stops accidents).
- **Sign-ups**: restaurants that signed up, oldest waiting first. Open one to see the details, the
  ID and bank check results, warnings and documents, then approve (creates the restaurant), ask for
  changes or reject, with a reason the partner sees.
- **Delivery zones**: a map of where we deliver. Draw a zone by clicking its corners, drag a corner
  to reshape it, pause one with a reason (heavy rain, a strike) that customers see, resume or delete
  it. Customers can only order from restaurants in the same zone as their address.
- **Home banners**: what customers see at the top of the app. Add one with a title, subtitle and what
  a tap opens (a restaurant, a collection, a cuisine or a search), optional start and end dates, then a
  picture. Switch on/off and reorder with one click (instant, undone if the server refuses).
- **Membership** (#40): the plans on sale, their benefits, price and refund days, and how many members each has. Changes
  apply to new purchases only.
- **Invites** (#41): rewards and limits, the last 30 days, and invites refused as self-referrals, which can be paid after all.
- **Gift cards** (#42): cards sold, their status and what unused ones still owe. Codes, names and messages are never shown.
- **Party orders** (#43): every request and booking, cancelling with everything back, and the rules (deposit, times).
- **Ads** (#46): approve or refuse restaurants' ads, stop a running one, see 30 days of views, paid taps, earnings and orders, and set
  prices, budgets and how many ads show. Marketing decides; finance and support can look.
- **Coupons**: every coupon with what it gives, where, who pays (platform or the restaurant), limits,
  uses and total given. Add or edit with field-level errors; switch on/off with one click (instant,
  undone if refused). Codes can't change once made; private coupons work only when typed.
- **Delivery zones** also have a **Deliveries: on time / slower (rain, lots of orders, traffic,
  festival) +N min** control that lengthens every ETA in the zone and tells customers why.
- **Order detail → Cancel order…**: reason, who caused it, a preview of the refund and any
  restaurant compensation or penalty, refund destination, and the customer's refunds this month.
  **Settings → Cancellations and refunds** holds the free-cancel time, penalty and monthly limits.
- **Finance**: **Restaurant payouts** by week (made automatically every Monday 6 am for last week, or
  with **Make payouts for this week**): each restaurant's orders, food sold, commission + GST,
  adjustments, TDS (5% when there's no PAN) and pay. **Send N to the bank** sends ready ones through
  the payout provider (simulated for now: fails with the reason when there's no bank account or a
  test account ending 0000); **Retry**, or **Mark paid…** with the UTR for money sent outside the app.
  **Invoice** downloads the commission tax invoice PDF. **GST, TDS and exports**: a month's food GST
  paid under section 9(5), GST on our fees and on commission, TDS withheld, and CSV downloads of sales
  and payouts for the accountant. **Company and tax settings**: name, address, GSTIN, PAN, state
  code, invoice prefix, SAC, TDS/TCS rates, automatic run and send.
- **Support desk** (#27): complaints that need a person (bigger claims, food quality, orders that
  didn't arrive, customers over their monthly refund limit) and restaurants disputing a charge.
  Open one to see the dishes, the customer's photos and note, their refunds this month and why it
  needs a person; refund any amount up to what's left of the order (0 turns it down), say whose
  fault it was (the restaurant's share comes off its next payout) and write the note the customer
  sees. For a dispute, **Give the charge back** or **Keep the charge**. Rules are in **Settings →
  Complaints**.
- **Restaurant alerts** (#29): kitchens that didn't accept orders in time (the orders were
  already rejected and refunded). Paused ones first. Call them, then **Handled**. When alerts and
  pauses happen: **Settings → Restaurants that don't answer**.
- **Reviews** (#28): reviews held back because they seem to have contact details or rude words
  (or all of them, if Settings → Ratings and tips says so). **Publish** or **Hide**; hidden ones
  can be published later. Stars count either way.
- **Messages**: **Support chats** from customers and riders (open ones first, "waiting" when they
  wrote last; refreshes every 10 s). Reply, then **Mark done**; anyone writing again reopens it.
  **Send an offer**: name, channel (app notification, SMS, WhatsApp, email), text in English and
  optionally Bengali and Hindi, and how many people have that channel switched on. Offers go only to
  them, each with an unsubscribe link. **Message log**: everything sent, simulated (no provider yet)
  or skipped (switched off), newest first, filtered by user id.
- **Payments**: every online payment attempt (paid, started, failed), every refund (to wallet or
  the original payment; waiting, sent, or failed after 10 tries), and the nightly **Daily check**
  against the gateway with each mismatch explained. Any day can be checked again on demand.
- **Settings**: customer fees (base delivery fee and distance, per-km fee, cap, platform fee, farthest
  delivery, small-cart limit and fee), a **Surge fee** switch with its amount and the reason customers
  see (rain, high demand, late night), and rider offers and pay (time to accept, riders per round, base and per-km pay, min/max).
  Values are typed in rupees and saved in paise. Services pick up a change within 30 seconds.
  Taxes are fixed by law and not editable.

- **Live map** (#30): riders online (green free, orange on a trip) and open trips (pickup blue,
  drop purple, red while no rider has taken it), refreshed every 10 s. Pick a trip to zoom to it;
  **Give to another rider** moves a trip before pickup and the old rider isn't offered it again.
- **Order detail → Refund…** (#30, support and admins): refund part or all of a delivered order
  to the wallet or the card/bank, with whose fault it was; it lands in the Support desk like a
  complaint. **Give to another rider…** is here too.
- **Delivery zones → extra fee** (#30): with a slowdown reason picked, add ₹10–50 to every order
  in the zone; it shows on the bill as a surge fee.
- **Staff** (#30, admins): everyone who can use the panel with a tick per area; changes apply at
  once and roll back if refused. **Add a colleague** shows a one-time password.
- **Audit log** (#30, admins): every change staff made, in plain words (refused ones in red),
  newest first, with **Details** for the request; click a name to see only that person.
- **Feature flags** (#31, admins): switch a feature on or off at once (the switch flips before
  the server answers and flips back if it refuses), or **Edit** who gets it: groups of people,
  zones, and a rollout percent. People stay in their slice as the percent grows.
- **Breach log** (#31, admins): write down a data leak the moment it is found; each row shows
  how many of the 72 hours to tell the Data Protection Board are left, and who has been told.
- Error reporting (#31): set `NEXT_PUBLIC_SENTRY_DSN` when building and `SENTRY_DSN` when
  running to send errors to Sentry. Errors only: no session replay, no tracing, no user details.

## Code

- `src/lib/dataProvider.ts`: maps Refine resources to our APIs (`orders`, `restaurants`, `users`,
  `settings`). Lists return `has_more` instead of a total count, so there's no `COUNT(*)` on big tables.
- `src/lib/listParams.ts`: page and filters to `limit`/`offset`/query, unit tested.
- Login is the same `@fd/web-auth` flow as the restaurant dashboard, with app `admin`.
