// 10.0.2.2 is the host machine as seen from the Android emulator.
export const config = {
  catalogUrl: process.env.EXPO_PUBLIC_CATALOG_URL ?? "http://10.0.2.2:8081",
  identityUrl: process.env.EXPO_PUBLIC_IDENTITY_URL ?? "http://10.0.2.2:8082",
  ordersUrl: process.env.EXPO_PUBLIC_ORDERS_URL ?? "http://10.0.2.2:8083",
  dispatchUrl: process.env.EXPO_PUBLIC_DISPATCH_URL ?? "http://10.0.2.2:8084",
  realtimeUrl: process.env.EXPO_PUBLIC_REALTIME_URL ?? "http://10.0.2.2:8085",
  ledgerUrl: process.env.EXPO_PUBLIC_LEDGER_URL ?? "http://10.0.2.2:8086",
  notifyUrl: process.env.EXPO_PUBLIC_NOTIFY_URL ?? "http://10.0.2.2:8087",
  // Map tiles for the address pin. OpenStreetMap is fine for development only;
  // production uses the Mappls (MapmyIndia) tile URL with its key.
  mapTileUrl: process.env.EXPO_PUBLIC_MAP_TILE_URL ?? "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
  mapAttribution: process.env.EXPO_PUBLIC_MAP_ATTRIBUTION ?? "© OpenStreetMap contributors",
};
