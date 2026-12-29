# Customer app

React Native (Expo SDK 58, expo-router), Android first.

## Run on your phone

1. Start the backend (`make up migrate seed`, then `make run-catalog`, `make run-identity` and `make run-orders`).
2. `cp .env.example .env` here and set the three URLs to your computer's LAN IP, e.g. `http://192.168.1.20:8081`.
3. `pnpm install` at the repo root, then `pnpm --filter @fd/customer start` and scan the QR code with
   Expo Go on Android (same Wi-Fi). OTPs appear in the identity service log.

For a standalone APK: `npx eas-cli@latest build -p android --profile preview` (needs an Expo account).

## What's here

- `src/app/(auth)`: phone, OTP (auto-submits at 6 digits, SMS autofill, 30 s resend timer), sign-up
  (name + date-of-birth picker; under-18s blocked on the phone and on the server).
- `src/app/(app)/index.tsx`: home. Location (falls back to Park Street with a note), a search box
  that opens the search screen, then the feed from `GET /v1/home`: banners (a tap opens a
  restaurant, a collection, a cuisine or a search), "What's on your mind?" cuisine chips and
  collection rows with **See all**. Below, every restaurant with filter chips (Sort, Rating 4.0+,
  Fast delivery, Pure veg, Under ₹300 for two, 🏷 Offers, Clear); open ones first; pull to refresh.
  Cards show the restaurant's best offer. Filter rules live in `src/lib/discovery.ts`, offer text in
  `src/lib/offers.ts`.
- `src/app/(app)/search.tsx`: search as you type (dishes grouped by restaurant, and restaurants);
  spelling doesn't have to be exact. Recent searches are kept only on the phone. Tapping a dish
  opens the restaurant scrolled to it, highlighted.
- `src/app/(app)/restaurant/[id].tsx`: menu by category with veg marks, egg / spice / allergen
  notes, lazy-loaded photos and Add / − n + steppers. Dishes served later ("Served 07:00–11:00")
  can't be added yet. Dishes with sizes or add-ons open `src/components/CustomiseSheet.tsx`: pick a
  size, tick extras (radio or checkbox by the group's rule, required groups marked), price updates
  live. "+" on such a dish asks "Repeat your last choice?". Rules live in `src/lib/customise.ts`;
  the cart (`src/lib/cart.ts`) keeps one line per dish + choices.
  Adding from a second restaurant asks before clearing the cart (one restaurant per cart).
- `src/app/(app)/addresses`: saved addresses (#16). `index` lists them (default first; edit,
  make default, delete with confirm, all optimistic) and, opened with `?pick=1`, chooses where the
  order goes. `edit` has a map with a fixed centre pin (drag the map to your door, +/- zoom,
  "Use my current location"), flat/floor, area (prefilled from the pin until you type), landmark,
  Home/Work/Other with your own name, and "use as default". Before saving, a quality check warns
  (never blocks) about a missing flat number or a pin that isn't in the area you typed.
  The map is our own small tile viewer in a WebView (`src/lib/mapHtml.ts`, `src/lib/mapMath.ts`);
  tiles come from `EXPO_PUBLIC_MAP_TILE_URL` (OpenStreetMap for development only).
- The home header shows where you're delivering (a saved address, else your location); tap it to change.
- `src/app/(app)/cart.tsx`: cart and checkout on one screen. Live bill from the server,
  the chosen saved address (with any quality warnings, Change and Edit), note, tip chips, pay online (UPI, cards, net banking; default), cash, or wallet when it covers the bill, one "Pay ₹total" / "Place order · ₹total" button.
- **Paying** (`src/lib/payments.ts`): placing an online order opens the payment page in an in-app browser (`expo-web-browser`), then asks the server where the payment stands. An unpaid order shows a 15-minute countdown with "Pay now" and "Pay cash instead". Cancelling a paid order asks where the refund goes (wallet: instant; original payment: 3-5 working days).
- **Favourites** (`src/app/(app)/favourites.tsx`, `src/components/Heart.tsx`, #34): a heart on every restaurant and dish; saved ones show on Home and in Favourites (linked from Your orders), grouped into your own collections.
- **Later, pickup, gift** (`src/components/SlotSheet.tsx`, `GiftFields.tsx`, #35 to #37): the cart offers a time slot, pickup at the counter, or sending the food to someone else with a tracking link to share.
- **Membership** (`src/app/(app)/membership.tsx`, `@fd/customer-core/member`, #40): plans, savings, renewing and cancelling; the cart shows the member line, or what joining would save.
- **Invite friends** (`src/app/(app)/invite.tsx`, #41) and **gift cards** (`src/app/(app)/gift-cards.tsx`, #42): both share messages and rules through `@fd/customer-core/rewards`.
- **Party orders** (`src/app/(app)/party/`, `@fd/customer-core/party`, #43): ask a restaurant for a price for 10 or more people, pay a deposit, then the rest. Reached from a menu or the orders screen.
- **Healthy and diet** (`src/components/DietChips.tsx`, `@fd/customer-core/diet`, #39): vegan, Jain, high protein, under 500 kcal and more, in search, on Home and in menus.
- **Group orders** (`src/lib/group.tsx`, `src/components/Group.tsx`, `src/app/(app)/group/`, #38): start one from a menu or the
  cart, share the link, watch dishes arrive live, lock and pay. To join, paste the link under Your orders.
- **Wallet** (`src/app/(app)/wallet.tsx`, linked from Your orders): balance and history.
- **Honest times** (`src/lib/delays.ts`): rain/rush banner on home, "Busy kitchen · +N min" on cards and the menu, reasons under the cart's ETA, and "Arriving by" on the order screen.
- **Why an order was cancelled** (`src/lib/reasons.ts`, #29): reason codes such as `no_response` ("The restaurant didn't respond in time") show as a sentence in the customer's language.
- **Rate and tip** (`src/app/(app)/rate/[id].tsx`, `src/lib/rating.ts`, #28): delivered orders show **Rate this order**. Big stars for the food and the delivery (the word for each star shows under them), tags that fit the stars, an optional review, then thanks with the restaurant's reply when it comes. Below it, tip the rider ₹20/₹30/₹50 or any amount, from the wallet when it covers it, otherwise by UPI or card. The restaurant page's rating opens **Reviews** (`src/app/(app)/reviews/[id].tsx`): the average, how the stars spread, and reviews with replies.
- **Get help** (`src/app/(app)/help/[id].tsx`, `src/lib/help.ts`, #27): on any order, **Get help with this order** lists what can be reported now. Food problems: tap + / − next to the dishes, add a photo (camera or gallery) where asked, an optional note, and wallet or original payment for online orders. Small problems are refunded at once; others show "a person will reply within N hours" and the help screen shows the answer when it comes (a notification opens it).
- **Notifications and messages** (`src/lib/push.ts`, `src/lib/chat.ts`, #26): the phone registers for push at log in and stops at log out; tapping one opens the order or chat. **Notifications** (from Your orders) has order updates on and every offers channel off until switched on. The order screen has **Chat** and **Call** for the rider once one is assigned (numbers stay hidden; calls use our number plus a PIN); **Chat with support** is on Your orders. Messages show at once and say "Not sent. Tap to try again" if the server refuses.
- **Cancel and reorder**: the Cancel button shows only while it works (with a countdown in the free-cancel time after acceptance); cancelled orders say who caused it and what was refunded; finished orders have **Order again** (`src/lib/reorder.ts`, today's menu and prices).
  An **Offers** box shows the best saving ("Save ₹80 with THAKUR20 · Apply"), the applied coupon with
  Remove, or why a coupon doesn't apply; **See all offers** (`src/components/OffersSheet.tsx`) lists
  every offer with its saving or "add ₹… more to unlock", plus a box for typed codes. The bill
  (`src/components/BillDetails.tsx`, also on the order screen) shows each fee with why it is there
  (small-cart fee with "add ₹… more to skip", rain/demand/late-night fee), GST split into food and
  fees, the discount, and "You're saving ₹…".
  Each checkout uses one idempotency key, so a retry can't create a second order.
- `src/app/(app)/order/[id].tsx`: live status over Socket.IO (`order:watch`, then
  `order:updated` and `rider:location`; polling every 5 s only while the socket is down),
  a restaurant → rider → home strip with distance and arrival estimate
  (`src/components/tracker.tsx`, `src/lib/tracking.ts`), timeline with times, big delivery
  OTP, items and bill. Cancel is optimistic and only offered before the restaurant accepts.
  A real map comes with the MapmyIndia keys. `orders.tsx`: history (20 a page, pull to
  refresh, older pages on demand) and Log out.
- `src/app/(app)/privacy.tsx` (#31, from Orders → Your data and privacy): what you agreed to
  and when, **Download my data** (one JSON file through the share sheet), **Delete my account**
  (says what is kept for tax law, asks before giving up wallet money, then signs out).
- `src/lib/flags.ts`: `useFlags()` reads `/v1/flags` every 5 minutes; `isOn(flags, key, fallback)`
  keeps the built-in behaviour when the server can't be reached. The tip box uses `tips`.
- `src/app/(app)`: signed-in screens. The root layout switches between the two groups with
  `Stack.Protected`, so a logged-out user can't reach app screens.
- `src/lib/session.ts`: tokens in SecureStore (Android Keystore), API client with automatic refresh.
- `src/lib/i18n.tsx`: starts in the phone's language (English, Bengali or Hindi), remembered per device.

## Usability rules for every screen

- One primary action per screen, at the bottom, within thumb reach; 52 dp minimum touch targets.
- Numeric keypad for numbers, autofill hints on every field, nothing typed twice.
- Errors in plain words next to the field, never codes; offline gets its own message.
- Text scales with the system font size (capped at 1.6×); screen-reader labels on all controls.
- Fonts are bundled (Noto Sans, Bengali, Devanagari); no font CDN, no session replay or analytics SDK.
