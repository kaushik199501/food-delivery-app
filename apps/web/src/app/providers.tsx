"use client";

import type { Locale } from "@fd/i18n/format";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";

import { PlacePicker } from "@/components/PlacePicker";
import { GroupHost } from "@/lib/group";
import { I18nProvider } from "@/lib/i18n";
import { PlaceProvider, usePlace } from "@/lib/place";
import { SessionProvider } from "@/lib/session";
import type { Spot } from "@/lib/spot";

export function Providers({ locale, messages, spot, children }: { locale: Locale; messages: Record<string, string>; spot: Spot | null; children: ReactNode }) {
  const [client] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: 1, staleTime: 5_000 } } }));
  return (
    <QueryClientProvider client={client}>
      <I18nProvider locale={locale} messages={messages}>
        <SessionProvider>
          <PlaceProvider initial={spot}>
            {children}
            <PickerHost />
            <GroupHost />
          </PlaceProvider>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>
  );
}

function PickerHost() {
  const { picking, setPicking } = usePlace();
  return picking ? <PlacePicker onClose={() => setPicking(false)} /> : null;
}
