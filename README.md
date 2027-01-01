# Food delivery app

Food (then groceries) delivery for Kolkata: customer app and website, restaurant dashboard,
rider app, admin, and Go microservices behind them.

- [Using the app](docs/using-the-app.md): what works today and how to try it
- [Deploy to AWS](docs/deploy-aws.md): a worked example for the dev environment
- [Architecture](docs/architecture.md): how the pieces fit

## Layout

```
backend/            Go services (one module, one binary per service)
  cmd/catalog/      restaurant discovery and menus  (:8081)
  cmd/identity/     logins and tokens                (:8082)
  cmd/orders/       quotes, orders, order lifecycle  (:8083)
  cmd/dispatch/     rider presence, offers, assignment (:8084)
  cmd/realtime/     Socket.IO gateway for live updates (:8085)
  cmd/ledger/       double-entry money records       (:8086)
  cmd/notify/       push, SMS, offers, chat, masked calls (:8087)
  cmd/idctl/        create staff/admin/rider accounts, generate dev keys
  cmd/seed/         loads fake Kolkata restaurants
  db/migrations/    golang-migrate SQL migrations
  db/queries/       SQL for sqlc
  api/              OpenAPI specs (a Go test keeps them in step with the routes)
  internal/         service code and shared platform packages
apps/customer/      customer app (Expo, Android first): see its README
apps/web/           customer website (Next.js, :3002): see its README
apps/restaurant/    restaurant dashboard (Next.js, :3000): see its README
apps/rider/         delivery partner app (Expo, Android first): see its README
apps/admin/         admin panel (Next.js + Refine, :3001): see its README
packages/           shared TypeScript: api-client, i18n, customer-core, web-auth, config
deploy/             server setup, Compose file and deploy script for AWS
docker-compose.yml  Postgres/PostGIS, Redis, Kafka for local dev
```

## See it working

`cp .env.example .env && make keys && make demo` starts the whole app in Docker (all services, the
customer website, restaurant dashboard and admin panel, seed data and demo logins). `make e2e` then runs a full order
end to end. Logins, phone setup and a 10-minute demo script are in [docs/demo.md](docs/demo.md). Billing software connects as described in [docs/pos-api.md](docs/pos-api.md).

## Run it locally

Needs Docker, Go 1.26+, and (for apps later) Node 20+ with pnpm.

```sh
cp .env.example .env
make tools          # sqlc + migrate, once
make keys           # dev secrets into .env, once
make up             # Postgres/PostGIS, Redis, Kafka
make migrate        # create tables
make seed           # 12 fake Kolkata restaurants with menus
make test           # unit + integration tests (own delivery_test database, so your dev data is safe)
make run-catalog    # :8081
make run-identity   # :8082, prints OTPs to its log in dev
make run-orders     # :8083
make run-dispatch   # :8084
make run-realtime   # :8085, Socket.IO at /socket.io/
make run-ledger     # :8086
make run-notify     # :8087, pushes and texts are only logged unless NOTIFY_PUSH=expo
```

The web apps call the Go services straight from the browser, so each service only answers origins listed in
`CORS_ORIGINS` (comma separated; the example `.env` has the restaurant dashboard on :3000, admin on :3001 and the customer website on :3002).

Try it:

```sh
# Restaurants within 4 km of Park Street, nearest first
curl "localhost:8081/v1/restaurants?lat=22.5535&lng=88.3520&radius_m=4000"
# Search by name or cuisine
curl "localhost:8081/v1/restaurants?lat=22.5535&lng=88.3520&q=biryani"
# One restaurant with its full menu (cached)
curl "localhost:8081/v1/restaurants/<id>"
```

### Log in (identity)

```sh
# Customer: OTP, then sign up if the number is new
curl -XPOST localhost:8082/v1/auth/otp/request -d '{"phone":"9830012345","app":"customer"}'
curl -XPOST localhost:8082/v1/auth/otp/verify  -d '{"phone":"9830012345","code":"<from log>","app":"customer"}'
curl -XPOST localhost:8082/v1/auth/signup      -d '{"signup_token":"...","full_name":"Priya Sen","date_of_birth":"1995-08-15"}'

# Staff: create an account, then email + password + authenticator app
set -a; . ./.env; set +a
IDCTL_PASSWORD='a long password' go -C backend run ./cmd/idctl create-staff -email admin@example.com -name Admin -role admin
curl -XPOST localhost:8082/v1/auth/login -d '{"email":"admin@example.com","password":"a long password","app":"admin"}'
# -> totp_setup_required: POST /v1/auth/totp/setup, scan otpauth_url, POST /v1/auth/totp/confirm
# Narrower staff roles (#30): staff_ops, staff_support, staff_catalog, staff_finance, staff_marketing
curl -XPOST localhost:8082/v1/admin/staff -H "Authorization: Bearer $ADMIN" \
  -d '{"email":"riya@example.com","full_name":"Riya Sen","roles":["staff_support"]}'   # -> temporary_password
# Restaurant teams (#44): an owner makes an invite link; the token goes in <dashboard>/invite#<token>
curl -XPOST localhost:8082/v1/team/invites -H "Authorization: Bearer $OWNER" \
  -d '{"email":"cook@example.com","role":"restaurant_staff","restaurant_ids":["<id>"]}'
curl "localhost:8082/v1/admin/audit?limit=20" -H "Authorization: Bearer $ADMIN"          # who changed what
curl -XPOST localhost:8083/v1/admin/orders/<id>/refund -H "Authorization: Bearer $ADMIN" \
  -d '{"refund_paise":12000,"fault":"restaurant","note":"Sorry, it arrived cold","refund_to":"wallet"}'
curl -XPOST localhost:8084/v1/dispatch/admin/orders/<id>/reassign -H "Authorization: Bearer $ADMIN" -d '{"reason":"Rider stuck"}'
curl -XPUT localhost:8081/v1/admin/zones/<id>/incident -H "Authorization: Bearer $ADMIN" \
  -d '{"paused":false,"delay_minutes":15,"delay_reason":"rain","extra_fee_paise":2000}'
```

### Find food (catalog)

```sh
curl "localhost:8081/v1/home?lat=22.5535&lng=88.3520"            # banners, cuisines, collections
curl "localhost:8081/v1/search?lat=22.5535&lng=88.3520&q=biriyani" # dishes + restaurants, typos ok
curl "localhost:8081/v1/restaurants?lat=22.5535&lng=88.3520&sort=rating&veg=1&max_eta=30"
```

### Place an order (orders)

```sh
# with a customer access token from the login above
curl -XPOST localhost:8083/v1/orders/quote -H "Authorization: Bearer $AT" -d '{
  "restaurant_id":"<id>","lines":[{"item_id":"<id>","quantity":2}],
  "address":{"text":"18 Park Street, Flat 3B","lat":22.5535,"lng":88.3520},"tip_paise":2000}'
# same body plus "payment_method":"cod","idempotency_key":"<random>" to POST /v1/orders
# a dish with sizes / add-ons: {"item_id":"<id>","quantity":1,"variant_id":"<size id>","addon_ids":["<id>"]}
# a coupon: add "coupon_code":"THAKUR20"; the quote's "coupon" says if it applies, "offers" lists the rest
curl localhost:8083/v1/offers -H "Authorization: Bearer $AT"   # offers for restaurant cards
# online: place with "payment_method":"online" (status awaiting_payment), then
curl -XPOST localhost:8083/v1/orders/<id>/pay -H "Authorization: Bearer $AT" -d '{}'
# open http://localhost:8083<checkout_url> in a browser and pay (test page, no real money)
curl -XPOST localhost:8083/v1/orders/<id>/payment-check -H "Authorization: Bearer $AT"  # now "placed", "paid"
curl localhost:8083/v1/wallet -H "Authorization: Bearer $AT"     # wallet balance and history
# safeguards: a busy kitchen (owner token) and a rainy zone (admin token) lengthen every ETA
curl -XPUT localhost:8081/v1/restaurants/<id>/busy -H "Authorization: Bearer $OWNER" -d '{"extra_minutes":20,"for_minutes":60}'
curl -XPUT localhost:8081/v1/admin/zones/<id>/delay -H "Authorization: Bearer $ADMIN" -d '{"minutes":15,"reason":"rain"}'
# staff cancel with who caused it; the refund rules decide the money
curl -XPOST localhost:8083/v1/admin/orders/<id>/cancel -H "Authorization: Bearer $ADMIN" -d '{"reason":"No rider","fault":"platform"}'
```

The seed adds three coupons: `WELCOME` (free delivery, first order), `FEAST100` (₹100 off on ₹499+)
and `THAKUR20` (20% off up to ₹120 at Thakurbari Kitchen, paid by the restaurant).

### Find a rider (dispatch)

```sh
# Create a rider once, log in with OTP using "app":"rider" to get $RT
go -C backend run ./cmd/idctl create-rider -phone 9830099999 -name "Rahul Das" -dob 1998-04-02
# Go online near the restaurant (the rider app repeats this every 15 s)
curl -XPOST localhost:8084/v1/dispatch/rider/online -H "Authorization: Bearer $RT" -d '{"lat":22.5540,"lng":88.3522}'
# When the restaurant accepts an order, it shows up here for 30 s
curl localhost:8084/v1/dispatch/rider/offers -H "Authorization: Bearer $RT"
curl -XPOST localhost:8084/v1/dispatch/rider/offers/<order_id>/accept -H "Authorization: Bearer $RT"
# New riders must send documents before going online (403 kyc_needed); numbers ending 0000 fail
curl -XPUT localhost:8084/v1/dispatch/rider/profile/kyc -H "Authorization: Bearer $RT" \
  -d '{"full_name":"Rahul Das","vehicle":"scooter","vehicle_number":"WB02AB1234","licence_number":"WB0220190001234","pan":"ABCDE1234F","bank_account":"123456789012","ifsc":"SBIN0001234"}'
# Cash held, bonuses, weekly statement, SOS
curl localhost:8084/v1/dispatch/rider/cash -H "Authorization: Bearer $RT"
curl localhost:8084/v1/dispatch/rider/weeks -H "Authorization: Bearer $RT"
```

### Money (ledger)

```sh
# After a delivery: what the rider earned and the COD cash they hold
curl localhost:8086/v1/ledger/rider -H "Authorization: Bearer $RT"
# Owner: next payout so far and past weekly payouts; invoice PDF for one
curl localhost:8086/v1/ledger/restaurants/<restaurant_id>/payouts -H "Authorization: Bearer $OWNER"
curl -o invoice.pdf localhost:8086/v1/ledger/payouts/<payout_id>/invoice.pdf -H "Authorization: Bearer $OWNER"
# Admin: make last week's payouts, send them, month GST/TDS summary, sales CSV
curl -XPOST localhost:8086/v1/ledger/admin/payout-runs -H "Authorization: Bearer $ADMIN" -d '{}'
curl -XPOST localhost:8086/v1/ledger/admin/payouts/send -H "Authorization: Bearer $ADMIN"
curl "localhost:8086/v1/ledger/admin/summary?month=2027-01" -H "Authorization: Bearer $ADMIN"
curl "localhost:8086/v1/ledger/admin/exports/sales.csv?from=2027-01-01&to=2027-01-31" -H "Authorization: Bearer $ADMIN"
# Admin: every posting for one order, and the whole ledger's sum (always 0)
curl localhost:8086/v1/ledger/orders/<order_id> -H "Authorization: Bearer $ADMIN"
curl localhost:8086/v1/ledger/trial-balance -H "Authorization: Bearer $ADMIN"
```

### Messages (notify)

```sh
# Customer: what they get (offers stay off until switched on), chat with support, call the rider
curl localhost:8087/v1/notify/preferences -H "Authorization: Bearer $CT"
curl -XPUT localhost:8087/v1/notify/preferences -H "Authorization: Bearer $CT" -d '{"marketing_sms":true}'
curl -XPOST localhost:8087/v1/notify/chat/support:me -H "Authorization: Bearer $CT" -d '{"body":"Where is my refund?"}'
curl -XPOST localhost:8087/v1/notify/calls -H "Authorization: Bearer $CT" -d '{"order_id":"<order_id>"}'
# Admin: support inbox, how many opted in, send an offer, everything sent
curl "localhost:8087/v1/notify/admin/support?status=open" -H "Authorization: Bearer $ADMIN"
curl "localhost:8087/v1/notify/admin/audience?channel=sms" -H "Authorization: Bearer $ADMIN"
curl -XPOST localhost:8087/v1/notify/admin/campaigns -H "Authorization: Bearer $ADMIN" \
  -d '{"name":"Rain offer","channel":"sms","content":{"en":{"title":"","body":"20% off tonight"}}}'
curl localhost:8087/v1/notify/admin/messages -H "Authorization: Bearer $ADMIN"
```

### Complaints (orders)

```sh
# Customer: what can be reported for an order, then report a missing dish (photos: add -F photo=@pic.jpg)
curl localhost:8083/v1/orders/<order_id>/help -H "Authorization: Bearer $CT"
curl -XPOST localhost:8083/v1/orders/<order_id>/tickets -H "Authorization: Bearer $CT" \
  -F 'ticket={"issue":"missing_items","items":[{"line_no":2,"quantity":1}]}'
# Restaurant: complaints and charges; accept or dispute
curl localhost:8083/v1/restaurants/<restaurant_id>/tickets -H "Authorization: Bearer $OWNER"
curl -XPOST localhost:8083/v1/tickets/<ticket_id>/respond -H "Authorization: Bearer $OWNER" -d '{"accept":false,"note":"Bag was sealed"}'
# Admin: the desk, a decision, a dispute, the rules
curl "localhost:8083/v1/admin/tickets?view=open" -H "Authorization: Bearer $ADMIN"
curl -XPOST localhost:8083/v1/admin/tickets/<ticket_id>/decide -H "Authorization: Bearer $ADMIN" \
  -d '{"refund_paise":20000,"fault":"restaurant","note":"Sorry about that"}'
curl -XPOST localhost:8083/v1/admin/tickets/<ticket_id>/dispute -H "Authorization: Bearer $ADMIN" -d '{"waive":true}'
curl localhost:8083/v1/admin/settings/support -H "Authorization: Bearer $ADMIN"
```

### Ratings and tips (orders)

```sh
# Customer: rate a delivered order, then tip the rider from the wallet
curl -XPUT localhost:8083/v1/orders/<order_id>/rating -H "Authorization: Bearer $CT" \
  -d '{"food_stars":5,"delivery_stars":4,"food_tags":["tasty"],"review":"Lovely biryani"}'
curl -XPOST localhost:8083/v1/orders/<order_id>/tip -H "Authorization: Bearer $CT" -d '{"amount_paise":3000,"method":"wallet"}'
# Anyone: a restaurant's rating and reviews
curl localhost:8083/v1/restaurants/<restaurant_id>/reviews
# Restaurant: its ratings, and a public reply
curl localhost:8083/v1/restaurants/<restaurant_id>/ratings -H "Authorization: Bearer $OWNER"
curl -XPOST localhost:8083/v1/ratings/<order_id>/reply -H "Authorization: Bearer $OWNER" -d '{"text":"Thank you!"}'
# Admin: reviews waiting for a check, publish or hide one
curl "localhost:8083/v1/admin/reviews?view=pending" -H "Authorization: Bearer $ADMIN"
curl -XPOST localhost:8083/v1/admin/reviews/<order_id>/moderate -H "Authorization: Bearer $ADMIN" -d '{"publish":false}'
# Restaurant operations (#29): missed orders, the sales dashboard, ops alerts and their rules
curl localhost:8083/v1/restaurants/<restaurant_id>/ops -H "Authorization: Bearer $OWNER"
curl "localhost:8083/v1/restaurants/<restaurant_id>/sales?days=30" -H "Authorization: Bearer $OWNER"
curl localhost:8083/v1/admin/restaurant-alerts -H "Authorization: Bearer $ADMIN"
curl -XPUT localhost:8083/v1/admin/settings/restaurant-ops -H "Authorization: Bearer $ADMIN" -d '{"accept_minutes":10}'
```

### Flags, privacy and monitoring (#31)

```sh
# Anyone: which feature flags are on for me (sign-in optional; lat/lng for zone flags)
curl "localhost:8081/v1/flags?lat=22.57&lng=88.36" -H "Authorization: Bearer $CT"
# Admin: list, change or remove flags
curl localhost:8081/v1/admin/flags -H "Authorization: Bearer $ADMIN"
curl -XPUT localhost:8081/v1/admin/flags/tips -H "Authorization: Bearer $ADMIN" \
  -d '{"description":"Tip the rider after delivery","enabled":true,"groups":["customer"],"zones":[],"percent":100}'
# Customer: everything we hold about me (three parts the app joins into one file)
curl localhost:8082/v1/me/data -H "Authorization: Bearer $CT"
curl localhost:8083/v1/orders/my-data -H "Authorization: Bearer $CT"
curl localhost:8087/v1/notify/my-data -H "Authorization: Bearer $CT"
# Customer: delete my account (refused while an order is under way, or with wallet money unless given up)
curl -XPOST localhost:8082/v1/me/delete -H "Authorization: Bearer $CT" -d '{"give_up_wallet_paise":0}'
# Admin: the breach log
curl localhost:8082/v1/admin/breaches -H "Authorization: Bearer $ADMIN"
# Metrics (never public; METRICS_ADDR, :9464 inside compose) and backups
make monitoring          # Prometheus with the alert rules on http://localhost:9090
make backup && make restore-check
```

### Live updates (realtime)

Apps keep one Socket.IO connection open instead of polling:

```js
import { io } from "socket.io-client";
const socket = io("http://localhost:8085", { auth: (cb) => cb({ token: accessToken }) });
socket.on("order:updated", ({ order_id, status }) => queryClient.invalidateQueries(["order", order_id]));
socket.emit("order:watch", { order_id }, (res) => console.log(res.ok)); // for rider:location on the map
```

Events and rooms are listed in [docs/architecture.md](docs/architecture.md#realtime).

## API conventions

- JSON, versioned paths (`/v1/...`).
- Errors: `{"error": {"code": "invalid_request", "message": "..."}}`. Forms that show problems next
  to each field also get `"fields": {"pan": "format", ...}` with a 422 (nested parts of a form use
  dotted keys, such as `variants.1` or `addon_groups.0.addons.2`).
- Money is always integer paise in fields ending `_paise`.
- `/healthz` (process up) and `/readyz` (dependencies reachable) on every service.

## Working on it

- Branch per feature, PR to `master`, CI must pass (gofmt, vet, `sqlc diff`,
  migrations up/down/up, tests against PostGIS).
- After editing SQL in `backend/db/queries`, run `make sqlc` and commit the output.
- After changing an endpoint, update `backend/api/<service>.yaml`, then `pnpm install && pnpm generate`
  and commit the regenerated `packages/api-client/src/gen`. CI checks both.
- TypeScript checks: `pnpm turbo run typecheck lint test`.
