"use client";

import { Refine } from "@refinedev/core";
import routerProvider from "@refinedev/nextjs-router";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Suspense, useMemo, useState, type ReactNode } from "react";

import { makeDataProvider } from "@/lib/dataProvider";
import { I18nProvider } from "@/lib/i18n";
import { SessionProvider, useSession } from "@/lib/session";

const resources = [
  {
    name: "orders",
    list: "/orders",
    show: "/orders/:id",
    meta: { label: "Orders" },
  },
  {
    name: "restaurants",
    list: "/restaurants",
    show: "/restaurants/:id",
    meta: { label: "Restaurants" },
  },
  { name: "users", list: "/users", meta: { label: "Users" } },
  { name: "settings", show: "/settings", meta: { label: "Settings" } },
];

function WithRefine({ children }: { children: ReactNode }) {
  const { api } = useSession();
  const dataProvider = useMemo(() => makeDataProvider(api), [api]);
  // Refine's router reads the URL's search params, which Next.js only allows
  // inside a Suspense boundary.
  return (
    <Suspense fallback={null}>
      <Refine
        dataProvider={dataProvider}
        routerProvider={routerProvider}
        resources={resources}
        // No usage data leaves this app.
        options={{
          disableTelemetry: true,
          syncWithLocation: true,
          warnWhenUnsavedChanges: true,
        }}
      >
        {children}
      </Refine>
    </Suspense>
  );
}

export function Providers({ children }: { children: ReactNode }) {
  const [client] = useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: { retry: 1, refetchOnWindowFocus: true, staleTime: 5_000 },
        },
      }),
  );
  return (
    <QueryClientProvider client={client}>
      <I18nProvider>
        <SessionProvider>
          <WithRefine>{children}</WithRefine>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>
  );
}
