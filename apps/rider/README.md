# Rider app (delivery partner)

React Native (Expo SDK 58, expo-router), Android first. English, Bengali, Hindi.

## Run on your phone

1. Start the backend (`make up migrate seed`, then the services; see the root README).
2. Create a rider: `set -a && . ./.env && set +a && go -C backend run ./cmd/idctl create-rider -phone 98XXXXXXXX -name "Rider Name" -dob 1998-04-02`.
3. `cp .env.example .env` here and set the URLs to your computer's LAN IP, e.g. `http://192.168.1.20:8084`.
4. `pnpm install` at the repo root, then `pnpm --filter @fd/rider start`.

Background location needs a development build (Expo Go can't run it):
`npx eas-cli@latest build -p android --profile development` (needs an Expo account), then
`pnpm --filter @fd/rider start --dev-client`. OTPs appear in the identity service log.

## How a rider uses it

1. **Log in** with the phone number our team registered (riders can't sign up in the app).
   The first time, **Your documents** asks for name, vehicle, number plate, driving licence, PAN and
   bank account. Each field says what's wrong if a number doesn't look right. Pick your zone.
   Once verified you can go online.
2. **Go online**: one big switch. The app asks for location, ideally "Allow all the time".
   While online, Android shows a notification and the phone reports its position every 15 s,
   also with the screen off.
3. **Offers** pop up with the payout, the distance to the restaurant and to the customer,
   and a 30-second countdown. Accept or Skip. If someone else was faster, the app says so.
   On the way to a restaurant, **Add to your trip** may appear: a second order the same way, with the extra pay
   and the extra distance. Take it only if you like; your first order's pay stays the same.
   With two orders the trip screen lists the stops in the best order with times. Tap a stop to open it.
4. **Go to the restaurant**: Navigate opens Google Maps. Show the big pickup code at the counter;
   the screen shows whether the food is still cooking or packed. The restaurant types the code to hand over.
5. **Deliver**: Navigate to the address, read the note, collect cash if it's cash on delivery
   (the amount is shown), type the customer's 4-digit code and tap Mark delivered.
6. **Earnings**: today's pay, tips and bonus on the home screen; the Earnings screen shows pay owed,
   cash held, the net (who pays whom), your rating from customers (after 5 rated deliveries) and
   tips added after delivery in the last 30 days (a notification says when one arrives), a weekly
   statement (arrows for past weeks) and recent trips.
7. **Cash**: a bar shows the cash held against the limit (₹2,000 by default). At the limit the app
   says to deposit it at the hub or by UPI; until staff record it you get no cash orders.
8. **Shifts**: book hours for the next 7 days, with the bonus for turning up. The home screen shows the next shift and,
   while it is on, the time counted so far. Rain, rush, late-night or festival pay shows on the home screen and in each offer.
9. **Bonuses**: "8 trips today, ₹100" cards with progress. Paid automatically when reached.
10. **Level**: Bronze, Silver or Gold from the last four weeks. The screen shows each number next to its target, what a level
   gives (earlier shifts, more on daily bonuses), a warning before a level would go down, and what never counts.
11. **Customer not answering**: at the door (within 300 m) tap **Customer not answering**. Call
   twice, wait out the timer, take a photo of the door and close. You are paid the trip; the app
   says whether to bring the food back to the restaurant or not.
12. **SOS**: hold the red SOS button for one second. Our team sees where you are and calls you.
   **Help** has the insurance cover, e-Shram and emergency numbers.
13. **Messages and calls**: on the way to the customer, **Chat with customer** and **Call customer**
   (our shared number plus a PIN, so neither of you sees the other's number). New delivery requests
   and customer messages also arrive as phone notifications. **Help → Chat with support** reaches our team.
14. **No signal?** "Delivered" and call taps are saved on the phone and sent when you're back online.

## Code

- `src/lib/tracking.ts`: online/offline and the background location task (expo-location +
  expo-task-manager, Android foreground service). Resumes after a restart if the rider was online.
- `src/lib/realtime.ts`: Socket.IO; `offers:changed` and `order:updated` refresh the screens at once.
  Polling (4 s without the socket, 20 s with it) is the safety net.
- `src/lib/shifts.ts`: pure helpers for the shifts screen (grouping by day, cancel cut-off, optimistic booking), unit tested.
- `src/lib/trip.ts`: pure helpers (step from status, countdown, maps links, cash to collect), unit tested.
- `src/lib/outbox.ts` + `queue.ts`: offline queue in SecureStore, retried every 15 s and on resume.
- `src/components/DoorWait.tsx` (closed-door flow with camera), `SOSButton.tsx` (1 s hold).
- `src/app/(app)`: `index` (home, online switch, offers, bonuses, cash bar), `trip` (pickup then drop),
  `earnings` (weekly statement), `documents` (KYC + zone), `cash`, `help`, `sos`.
- Env: `EXPO_PUBLIC_SUPPORT_PHONE` (rider support line) and `EXPO_PUBLIC_MASKED_CALL_NUMBER`
  (stub until masked calls launch).
