# Customer app

React Native (Expo SDK 58, expo-router), Android first.

## Run on your phone

1. Start the backend (`make up migrate seed`, then `make run-catalog` and `make run-identity`).
2. `cp .env.example .env` here and set both URLs to your computer's LAN IP, e.g. `http://192.168.1.20:8081`.
3. `pnpm install` at the repo root, then `pnpm --filter @fd/customer start` and scan the QR code with
   Expo Go on Android (same Wi-Fi). OTPs appear in the identity service log.

For a standalone APK: `npx eas-cli@latest build -p android --profile preview` (needs an Expo account).

## What's here

- `src/app/(auth)`: phone, OTP (auto-submits at 6 digits, SMS autofill, 30 s resend timer), sign-up
  (name + date-of-birth picker; under-18s blocked on the phone and on the server).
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
