// Browser-visible service URLs. Next.js inlines NEXT_PUBLIC_* at build time.
export const config = {
  catalogUrl: process.env.NEXT_PUBLIC_CATALOG_URL ?? "http://localhost:8081",
  ordersUrl: process.env.NEXT_PUBLIC_ORDERS_URL ?? "http://localhost:8083",
  dispatchUrl: process.env.NEXT_PUBLIC_DISPATCH_URL ?? "http://localhost:8084",
  realtimeUrl: process.env.NEXT_PUBLIC_REALTIME_URL ?? "http://localhost:8085",
  ledgerUrl: process.env.NEXT_PUBLIC_LEDGER_URL ?? "http://localhost:8086",
};
