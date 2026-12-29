# Demo: run the whole app and place an order end to end

Everything runs on your computer with Docker. Phones (customer and rider apps) talk to it over
your Wi-Fi. Outside services that aren't signed up yet are simulated: SMS codes are printed
in the log instead of sent, online payments go through a test payment page (no real money), maps use straight-line distance.

## 1. Start it (about 3 minutes the first time)

You need Docker, Go 1.26, Node 22 and pnpm 9.

```sh
cp .env.example .env
make keys        # once: dev signing and encryption keys, appended to .env
make demo        # builds and starts every service, the three web apps, seed data and demo logins
```

When it finishes:

| What | Where |
|---|---|
| Customer website | http://localhost:3002 |
| Restaurant dashboard | http://localhost:3000 |
| Admin panel | http://localhost:3001 |
| Backend services | http://localhost:8081 to 8087 |

Check it works without touching a phone: `make e2e` runs a full order (customer orders, restaurant
accepts, rider is found, pickup and delivery codes, ledger balances) in about 2 seconds and prints each step.

Stop with `make demo-down`. Your data stays; `docker compose --profile app down -v` wipes it.

## 2. Demo logins

| App | Login | Password or code |
|---|---|---|
| Admin panel | `admin@demo.test` | `Demo-Admin-2027` |
| Restaurant dashboard (Thakurbari Kitchen, Park Street) | `owner@demo.test` | `Demo-Kitchen-2027` |
| Rider app | `9830000101` (Ravi) or `9830000102` (Sumit) | code from `make otp` |
| Customer app or website | any mobile number; first login asks for name and date of birth | code from `make otp` |

- Staff logins ask for two-factor on first use: scan the QR code with Google Authenticator or
  any authenticator app, then type its 6-digit code. Next time only the 6-digit code is asked.
- Phone logins: tap **Send code**, then run `make otp` on the computer to see the code.
- These accounts are created only when `APP_ENV` is not `production`.

### A new restaurant signs up

1. Open the dashboard, tap **List your restaurant**, create a login (18+), then log in and set up
   the authenticator app.
2. Fill in the 5 steps. Any well-formed numbers work, for example FSSAI `12819019000123`, PAN
   `ABCPD1234E`, IFSC `SBIN0001234`, account `000123456789`. Checks are simulated: a number whose
   digits end in `0000` fails on purpose, so you can see that message.
3. In the admin panel open **Sign-ups**, open it, look at the documents and **Approve**. The
   partner's screen then offers **Open my dashboard**.

### Order on the website (no phone needed)

1. Open http://localhost:3002, pick an area such as Park Street, and open **Thakurbari Kitchen**.
2. Add dishes, open the cart, and log in with any mobile number (`make otp` shows the code).
3. Save an address, apply `THAKUR20`, choose **Pay online** and press **Pay** on the test payment page,
   or choose cash.
4. Tap the heart on a restaurant or dish. It shows on the home page and under **Account > Favourites**,
   where you can group favourites into collections.
5. In the cart, try **Pickup**, **Choose a time**, or **Order for someone else** and share the tracking link.
   A scheduled order reaches the kitchen shortly before its time.
6. Tap **Order together**, send the link to a second login, and add dishes on both. The host locks it and
   pays; both see who had what.
7. In search, tap **Vegan** or **Under 500 kcal** without typing: every dish nearby that fits is listed. Menus have the same filters.
8. Accept the order on the restaurant dashboard. The order page changes on its own.

### Membership

1. With a cart of ₹299 or more, tap **See membership** under the offers and join with a test payment or the wallet.
2. Back in the cart the delivery fee is gone and 10% comes off the food. **Account, Membership** shows what you saved.
3. Cancel before using it on an order to get the full price back. In the admin panel, **Membership** changes the plans.

### Invites and gift cards

1. **Account, Invite friends**: share the link. Open it in a private window, log in with another number, and accept. When that
   customer's first delivery of ₹199 or more arrives at a different address, both wallets get ₹75.
2. **Account, Gift cards**: buy one with a test payment and press **Send**. Open the link in the other window and add it to the wallet.
3. In the admin panel, **Invites** changes the rewards and **Gift cards** shows what unused cards still owe.

### Two orders on one trip

Place two orders at Thakurbari Kitchen from addresses close to each other. Accept the first on the dashboard and take it
in the rider app, then accept the second: the rider's home shows **Add to your trip** with the extra pay. Add it and the
trip screen lists four stops. After pickup, the second customer's order page says one order is dropped off first. The
rules are in admin **Settings → Dispatch**.

### Rider shifts and rain pay

1. In the admin panel open **Shifts and extra pay**. Switch on ₹15 for rain: the rider's home shows it, and each new offer says how much of the pay is rain pay.
2. Under **Open a shift**, pick tomorrow, the hours, how many riders and a bonus. In the rider app open **Shifts** and book it. Booking the last place twice, or two shifts at the same hours, is refused with a reason.
3. Thirty minutes before the start the rider gets a reminder. Online time during the shift is counted; after it ends the shift shows as attended or missed, and the bonus is in **Earnings**.

### Rider levels

In the admin panel, **Settings → Rider levels**, set silver to a few deliveries. Within ten minutes a rider who has them moves up and gets a notification. The rider app's home shows the level; tap it for the numbers, the targets and how it works.

### Rider pay

In the rider app open **Earnings → Withdraw or take an advance**. A verified rider with at least ₹100 due, after the cash they hold, can withdraw it for ₹5; the money goes through a test bank (an account ending 0000 is refused and the balance stays). For an advance without waiting four weeks, set **Settings → Rider pay → Days of earning before a first advance** to 0 in the admin panel. Finance sees every payout under **Finance → Rider payouts**.

### Analytics

In the admin panel open **Analytics** for orders, sales, delivery time and cancellations by day and zone, against the days before. Point at a bar for that day's figure. **Download CSV** gives the same figures as a spreadsheet, and **Customers who came back** shows how many new customers of each week or month ordered again. Orders delivered long after they were placed, as test orders often are, make the delivery time look very long.

### Fraud checks

On the website, order with the first-order coupon, log out, make a second account in the same browser and try the coupon again: the cart says it was already used from this phone. With a third account a case shows up within ten minutes in the admin panel under **Fraud checks**, where you can limit or block an account, unblock it, or close the case.

### Connect a till

1. In the restaurant dashboard, as an owner, open **Till (POS)**, name the till and press **Make a key**. Copy the key.
2. `curl -H "Authorization: Bearer <key>" http://localhost:8083/v1/pos/menu` shows the menu; [pos-api.md](pos-api.md) has the rest.
3. Run any small web server on this computer, enter its address (plain http is fine in development) and press **Send a test**. New orders then arrive there too.
   With `make demo` the services run inside Docker, so use `http://host.docker.internal:<port>` (Docker Desktop) instead of `localhost`.

### Business insights

1. Open a restaurant's menu on the website and add a dish. Log in and order, and let the order be delivered.
2. In the restaurant dashboard, as an owner or manager, open **Insights**. Within 15 seconds it shows the visit and the cart, and the order after it's placed.
3. The hour-by-hour week, new and returning customers and dishes fill up with delivered orders. The comparison needs 10 delivered orders here and at 5 other restaurants nearby.

### Sponsored listings

1. In the restaurant dashboard, as an owner, open **Ads** and press **Make an ad**. Set the most for a tap and a budget a day, then **Send for review**.
2. In the admin panel open **Ads** and press **Approve**. It shows within 30 seconds.
3. Open the website or app at an address where that restaurant is open but isn't first in the list. It appears at the top of **All restaurants**, marked **Ad**.
4. Tap it. Within 15 seconds **Ads** in the dashboard shows the view and the paid tap. Tapping again the same day is free.
5. After midnight in India the day's total, with GST, appears in **Payouts** as **Ads, with GST**.

### A restaurant's own offer

1. In the restaurant dashboard open **Offers**, press **New offer** and pick what you want: new customers, bigger orders or more orders.
2. Change the numbers if you like and press **Start offer**. It appears in the customer's cart and, within a minute, on the restaurant's card.
3. After a delivered order that used it, the card shows orders, food sold, what you gave and new customers. **Pause** stops it at once.
4. In the admin panel, **Coupons** lists it, can stop it, and sets the limits for every restaurant.

### Restaurant team

1. In the restaurant dashboard open **Team**, type an email, pick **Kitchen** and press **Make invite link**.
2. Open the link in a private window, fill in the form and log in: only **Orders** and **Menu** show.
3. Back in **Team**, change that person to **Manager**. Their next page load (within 15 minutes) shows hours, reviews and sales too.
4. **Add another outlet** starts a second application. Once it's approved the top bar switches between outlets and **Sales** can show them all.

### Party orders

1. In the restaurant dashboard open **Party orders**, tick **Take party orders** and save.
2. As a customer open that restaurant's menu, tap **Plan a party order**, pick a day and dishes and ask for a price.
3. In the dashboard press **Send a price** (add a line for delivery if you like). The customer pays the deposit, then the rest.
4. It joins the kitchen's orders three hours before the time. In the admin panel, **Party orders** lists them and holds the rules.

## 3. Put the apps on Android phones

Both phones must be on the same Wi-Fi as the computer. Find the computer's address
(`ipconfig getifaddr en0` on a Mac, `hostname -I` on Linux), say `192.168.1.20`.

```sh
pnpm install
cp apps/customer/.env.example apps/customer/.env   # set every URL to http://192.168.1.20:<port>
cp apps/rider/.env.example apps/rider/.env         # same
pnpm --filter @fd/customer start                   # scan the QR code with Expo Go
pnpm --filter @fd/rider start --dev-client         # rider needs a development build, see apps/rider/README.md
```

On an Android emulator on the same computer, skip the `.env` step: the apps already use `10.0.2.2`.

## 4. The demo script (about 10 minutes)

Have three screens ready: the restaurant dashboard on a laptop, the customer app on one phone,
the rider app on another. Admin on a second browser tab.

1. **Restaurant opens.** Log in to the dashboard as the owner. Thakurbari Kitchen shows **Open**.
   Turn the sound on when the browser asks: new orders ring.
2. **Rider goes online.** Log in to the rider app as Ravi and flip **Go online**. Allow location.
   (Ravi needs to be within a few km of Park Street. On an emulator, set the location to
   22.5535, 88.3520 in the emulator's Location settings.)
3. **Customer orders.** In the customer app, log in with your own number, pick Thakurbari Kitchen,
   add Fish Fry and Kosha Mangsho, check the bill (delivery fee, platform fee, GST), choose cash on
   delivery and place the order.
4. **Restaurant accepts.** The order rings on the dashboard within a second. Tap **Accept**, choose
   a cooking time. The customer's screen moves to *Preparing* with the time.
5. **Rider gets the offer.** Ravi's phone shows the offer with pay and distances and a 30-second
   countdown. Tap **Accept**. The customer now sees the rider's name and, once the rider moves,
   the rider on the tracker.
6. **Food is ready.** On the dashboard tap **Ready**. At the counter the rider shows the big pickup
   code; the restaurant types it and taps **Hand over**. A wrong code gets a clear message.
7. **Delivery.** The customer's screen shows a 4-digit delivery code. The rider types it and taps
   **Mark delivered**, after collecting the cash amount shown.
8. **Money.** In the rider app open **Earnings**: today's pay and cash held. In the admin panel open
   the order: every status with its time. The ledger booked the sale, the 20% commission plus GST,
   and the rider's pay, and it still balances.
9. **Admin controls.** In admin **Settings** change the platform fee, wait 30 seconds, and the next
   customer bill shows it. Pause the restaurant from **Restaurants** and the customer app shows it
   as closed.
10. **Zones and hours.** In admin **Delivery zones** pause "Kolkata launch area" with the reason
    "Heavy rain": the customer app shows the reason and won't take orders until you resume. On the
    dashboard **Hours** tab, set today's hours to a time that has passed and save: the customer
    app shows Thakurbari as closed with when it opens. Set it back to **Open 24 hours** after.
11. **Sizes and add-ons.** In the customer app tap **Add** on Kosha Mangsho: a sheet asks for the
    size and offers sides, and the price changes as you pick. Tap **+** again and it asks whether to
    repeat the last choice. The cart, the kitchen card and the rider's list show "Full (4 pcs) ·
    Luchi". Nawabi Handi's biryanis and Gariahat's Egg Roll (a required choice) have them too.
12. **Menu editor.** On the dashboard **Menu** tab tap **+ Add section** ("Breakfast"), then
    **+ Add dish**: name, veg or non-veg, spice, allergens, "only at certain times", two sizes and
    an "Extras" group. Save, open **Edit** and add a photo. The customer app shows it straight away
    (pull to refresh).
13. **Finding food.** On the customer home screen swipe the banners, tap a cuisine chip, open
    "Top rated near you" with **See all**, and try the filter chips (Rating 4.0+, Fast delivery,
    Pure veg, Sort). Tap the search box and type `biriyani` (misspelt on purpose) or `chingri`:
    dishes come up grouped by restaurant, and tapping one opens the menu at that dish. Your recent
    searches are listed next time. In admin **Home banners** add a banner that opens Thakurbari
    Kitchen with a picture: it shows in the app within a minute.
14. **Offers and the bill.** Restaurant cards show their best offer (🏷), and the **Offers** chip
    lists only restaurants with their own. In Thakurbari Kitchen add one plate (under ₹149): the
    bill shows a small-cart fee with "add ₹… more to skip this fee". Add more food; the cart says
    "Save ₹… with THAKUR20". Tap **Apply**: the discount and "You're saving ₹…" appear, and GST
    drops with it. **See all offers** lists the rest, with "add ₹… more to unlock" on the ones the
    cart can't use yet, and a box for typed codes. In admin **Settings** switch the **Surge fee**
    on with "Rain": the next bill has a "Rain fee" line. Switch it off again. In admin **Coupons**
    make a private code and type it in the cart. After the order, the restaurant's card says
    "Your offer THAKUR20: ₹… off", and admin **Orders** shows who paid for the discount.
15. **Paying online.** In the cart leave **UPI, cards, net banking** selected and tap **Pay ₹…**.
    The test payment page opens: pick UPI and tap **Pay**. Back in the app the order is waiting for
    the restaurant as usual. Order again and tap **Make this payment fail**: the order screen says
    no money was taken, counts down the 15 minutes left, and offers **Pay ₹… now** and **Pay cash
    on delivery instead**. Pay, then cancel before the restaurant accepts and choose **Wallet
    (instant)**: the money is in **Your orders → Wallet** at once, and the next cart offers
    **Wallet (₹…)** as a way to pay. In admin **Payments** see each attempt, the refund, and under
    **Daily check** tap **Check this day now** for today: every payment matches the gateway.
16. **Honest times and fair cancels.** On the dashboard set **Kitchen speed** to **Busy: +20 min**:
    the banner says until when, and in the app Thakurbari shows "Busy kitchen · +20 min" with a
    longer time. In admin **Delivery zones** set the zone to **Slower: rain**: the app's home shows
    "It's raining in your area…" and the cart explains the extra minutes. Place an order: the order
    screen says **Arriving by …**. Accept it on the dashboard at once: the app still offers
    **Cancel** with a short countdown; after it, it says the kitchen has started. In admin open the
    order, tap **Cancel order…**, pick who caused it and read what will happen to the money before
    confirming. In the app, a finished order has **Order again**. Set both back to normal.

17. **Rider safety and cash.** In admin **Riders** see Ravi verified, his vehicle and the cash he
    holds after the cash order. Tap **Record deposit**, keep the amount, pick **Cash at the hub**:
    the cash goes to ₹0 and the rider app's cash bar empties. In **Bonuses** add "3 trips today,
    ₹50" for today: the rider home shows it with progress. In the rider app hold **SOS** for a
    second: admin shows a red banner; open **SOS**, write "Called, all fine" and close it. On a
    delivery, near the door tap **Customer not answering**, call twice, wait, photograph the door
    and close: the customer's order says it couldn't be delivered and the rider is still paid.
    (Riders log in with a fresh number in the app go to **Your documents** first; a number ending
    0000 fails the simulated check.)

18. **Payouts.** In admin **Finance** the week before this one already has payouts (made on Monday
    at 6 am; for an older week press **Make payouts for this week**). Open an **Invoice**: a tax
    invoice for the commission and the payout statement. Press **Send … to the bank**: demo
    restaurants have no bank account, so it fails and says so; press **Mark paid…** and type any
    reference like `UTR12345678`. On the dashboard (log in as the owner) open **Payouts**: the next
    payout so far, and last week's payout with its invoice and order list. **GST, TDS and exports**
    shows the month's tax figures and downloads CSVs for the accountant.
19. **Messages.** While an order is on its way, tap **Chat** on the customer's order screen and
    write "Ring 98300 12345, gate 2": the rider sees it with the number hidden and can answer from
    the trip screen. **Call** dials our shared number with a PIN, so nobody sees a real number (only once
    `NOTIFY_MASKED_NUMBER` is set in `.env`; until then it says calls aren't set up). In
    the customer app open **Chat with support** (under Orders) and write; in admin **Messages** the
    chat shows as waiting: reply and **Mark done**. In the customer app open **Notifications** and
    switch on offers by SMS; in admin **Messages → Send an offer** the count goes up by one: send
    one, then see it (with its unsubscribe link) in **Message log**. Without push keys and SMS
    providers every message is "simulated": recorded in the log, not delivered.
20. **Complaints.** Open a delivered order in the customer app and tap **Get help with this
    order**. Pick **Something is missing**, tap + next to one dish and **Send**: it is refunded to
    the wallet at once. On another delivered order pick **Food quality**, add a photo and send: it
    says a person will reply. In admin **Support desk** open it, see the photo and the customer's
    refunds this month, refund part of it with a note: the customer's help screen shows it and a
    notification arrives. On the dashboard **Complaints** shows both with the charge to come off
    the next payout; **Dispute** one with a reason, then in admin **Support desk → Restaurant
    disputes** press **Give the charge back**. Complaint rules are in admin **Settings →
    Complaints**.
21. **Ratings and tips.** On a delivered order tap **Rate this order**: pick stars for the food
    and the delivery, tap a tag or two, write a short review and **Submit rating**. Under it, tip
    the rider ₹30 from the wallet (or by UPI on the test page): the rider gets a notification and
    the tip shows in **Earnings** with their rating. Back on the restaurant page the rating and
    count have changed; tap them to read the reviews. On the dashboard **Reviews** reply to the
    review: the reply shows under it in the app. Write a review with a phone number in it: it
    waits in admin **Reviews** until you **Publish** or **Hide** it.
22. **Restaurant operations.** Place an order and leave it on the dashboard: the card counts down
    "Accept within 8 min or it's cancelled". Let it run out and the order is rejected for the
    kitchen and the customer refunded in full ("The restaurant didn't respond in time"). After 2
    misses in a day the dashboard warns and admin **Restaurant alerts** lists the kitchen; after 3
    the restaurant is paused until the kitchen switches **Taking orders** back on. (Change the
    times in admin **Settings → Restaurants that don't answer**.) As the owner, open **Sales** for
    the week's sales, the rush hours and best sellers. On a tablet held upright the board shows
    new orders on the left and cooking/ready on the right.

23. **Admin operations.** As the demo admin open **Staff → Add a colleague**, tick **Support**
    and note the temporary password. Log in as them in a private window: the menu shows only
    orders, customers, complaints and the like, and **Settings** says the role doesn't cover it.
    Back as admin, open **Audit log** to see both of you, with refused attempts in red. On a
    delivered order use **Refund…**; on one going to the restaurant use **Give to another
    rider…**. **Live map** shows riders online and trips waiting, refreshed every 10 seconds.
    In **Delivery zones** pick **Slower: rain** and **+₹20 fee**: the next quote in the app
    shows a ₹20 rain surge. Set it back to **On time** afterwards.

24. **Privacy and flags.** In admin **Feature flags** switch **tips** off: within five minutes
    (or after reopening the app) a delivered order's rating screen has no tip box. Switch it back
    on. In the customer app open **Orders → Your data and privacy**: it lists what you agreed to
    and when, **Download my data** shares one file with everything we hold, and **Delete my
    account** explains what happens to orders and wallet money before it asks. Admin **Breach
    log** is where a data leak is written down; it shows how many of the 72 hours to report are
    left.

## When something goes wrong

- `make demo` says a port is in use: something else is on 3000 to 3002, 5432, 6379, 9092 or 8081-8087.
  Stop it (or `make demo-down` an earlier run) and try again.
- No offer reaches the rider: the rider must be **online** and within the delivery radius of the
  restaurant. Check the rider's location.
- A phone can't connect: the URLs in the app's `.env` must use the computer's Wi-Fi address, not
  `localhost`, and the computer's firewall must allow ports 8081-8087.
- See what a service is doing: `docker compose logs -f orders` (or catalog, identity, dispatch,
  realtime, ledger, notify).
- Something failed and you want to see the numbers: `make monitoring`, then open
  http://localhost:9090/alerts (alert rules) or query `http_request_duration_seconds_count`.
- Start fresh: `docker compose --profile app down -v && make demo`.

## Legal checklist (checked for this demo)

| Rule | Where it stands |
|---|---|
| Age at signup | Date of birth is required; under-18s are refused by the server (identity `MinAge`). |
| Self-hosted fonts | Web apps bundle Noto Sans with `@fontsource`; mobile apps bundle the font files. No request goes to Google Fonts. |
| No session replay | No replay or heatmap tool anywhere; Sentry (when turned on) is errors only. |
| Unsubscribe links | Offers go only to people who switched that channel on (consent time recorded); every SMS, WhatsApp and email offer carries a signed one-tap unsubscribe link, and the app's Notifications screen turns any channel off. |
| Consent and erasure (DPDP) | Every consent is recorded with the policy version; people can download their data and delete their account in the app; erasure reaches every service; breaches are logged with the 72-hour clock. |
| Two more rules | Not named yet. |
