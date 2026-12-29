// Browser-visible service URLs. Next.js inlines NEXT_PUBLIC_* at build time.
export const config = {
  catalogUrl: process.env.NEXT_PUBLIC_CATALOG_URL ?? "http://localhost:8081",
  identityUrl: process.env.NEXT_PUBLIC_IDENTITY_URL ?? "http://localhost:8082",
  ordersUrl: process.env.NEXT_PUBLIC_ORDERS_URL ?? "http://localhost:8083",
  dispatchUrl: process.env.NEXT_PUBLIC_DISPATCH_URL ?? "http://localhost:8084",
  realtimeUrl: process.env.NEXT_PUBLIC_REALTIME_URL ?? "http://localhost:8085",
  ledgerUrl: process.env.NEXT_PUBLIC_LEDGER_URL ?? "http://localhost:8086",
  notifyUrl: process.env.NEXT_PUBLIC_NOTIFY_URL ?? "http://localhost:8087",
  // Map tiles for placing the restaurant's pin. OpenStreetMap is for development only.
  mapTileUrl: process.env.NEXT_PUBLIC_MAP_TILE_URL ?? "https://tile.openstreetmap.org/{z}/{x}/{y}.png",
  mapAttribution: process.env.NEXT_PUBLIC_MAP_ATTRIBUTION ?? "© OpenStreetMap contributors",
};
