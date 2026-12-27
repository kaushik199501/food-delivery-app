// 10.0.2.2 is the host machine as seen from the Android emulator.
export const config = {
  catalogUrl: process.env.EXPO_PUBLIC_CATALOG_URL ?? "http://10.0.2.2:8081",
  identityUrl: process.env.EXPO_PUBLIC_IDENTITY_URL ?? "http://10.0.2.2:8082",
  ordersUrl: process.env.EXPO_PUBLIC_ORDERS_URL ?? "http://10.0.2.2:8083",
  dispatchUrl: process.env.EXPO_PUBLIC_DISPATCH_URL ?? "http://10.0.2.2:8084",
  realtimeUrl: process.env.EXPO_PUBLIC_REALTIME_URL ?? "http://10.0.2.2:8085",
  ledgerUrl: process.env.EXPO_PUBLIC_LEDGER_URL ?? "http://10.0.2.2:8086",
};
