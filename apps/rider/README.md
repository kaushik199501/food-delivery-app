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
2. **Go online**: one big switch. The app asks for location, ideally "Allow all the time".
   While online, Android shows a notification and the phone reports its position every 15 s,
   also with the screen off.
3. **Offers** pop up with the payout, the distance to the restaurant and to the customer,
   and a 30-second countdown. Accept or Skip. If someone else was faster, the app says so.
4. **Go to the restaurant**: Navigate opens Google Maps. Show the big pickup code at the counter;
   the screen shows whether the food is still cooking or packed. The restaurant types the code to hand over.
5. **Deliver**: Navigate to the address, read the note, collect cash if it's cash on delivery
   (the amount is shown), type the customer's 4-digit code and tap Mark delivered.
6. **Earnings**: today's pay on the home screen; the Earnings screen shows pay owed, cash held,
   the net (who pays whom) and recent trips.

## Code

- `src/lib/tracking.ts`: online/offline and the background location task (expo-location +
  expo-task-manager, Android foreground service). Resumes after a restart if the rider was online.
- `src/lib/realtime.ts`: Socket.IO; `offers:changed` and `order:updated` refresh the screens at once.
  Polling (4 s without the socket, 20 s with it) is the safety net.
- `src/lib/trip.ts`: pure helpers (step from status, countdown, maps links, cash to collect), unit tested.
- `src/app/(app)`: `index` (home, online switch, offers), `trip` (pickup then drop), `earnings`.
