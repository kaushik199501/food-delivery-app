// Fonts are bundled from @fontsource and served by this site: no request
// to Google or any other font host (a legal requirement for the project).
import "@fontsource/baloo-2/700.css";
import "@fontsource/baloo-2/800.css";
import "@fontsource/baloo-da-2/700.css";
import "@fontsource/baloo-da-2/800.css";
import "@fontsource/hind/400.css";
import "@fontsource/hind/600.css";
import "@fontsource/hind-siliguri/400.css";
import "@fontsource/hind-siliguri/600.css";
import "./globals.css";

import type { Metadata, Viewport } from "next";
import type { ReactNode } from "react";

import { Footer, Header } from "@/components/Header";
import { config } from "@/lib/config";
import { getLocale, getMessages, getSpot, getT, siteUrl } from "@/lib/server";

import { Providers } from "./providers";

export async function generateMetadata(): Promise<Metadata> {
  const t = await getT();
  return {
    metadataBase: new URL(siteUrl()),
    title: { default: `${t("web.metaTitle")} | ${config.brand}`, template: `%s | ${config.brand}` },
    description: t("web.metaDescription"),
    openGraph: { siteName: config.brand, type: "website", locale: "en_IN" },
  };
}
export const viewport: Viewport = { width: "device-width", initialScale: 1, themeColor: "#f2b705" };

export default async function RootLayout({ children }: { children: ReactNode }) {
  const [locale, spot, t] = await Promise.all([getLocale(), getSpot(), getT()]);
  return (
    <html lang={locale} data-scroll-behavior="smooth">
      <body>
        <Providers locale={locale} messages={getMessages(locale)} spot={spot}>
          <a className="skip" href="#main">
            {t("web.skip")}
          </a>
          <Header />
          <main id="main" tabIndex={-1}>
            {children}
          </main>
          <Footer />
        </Providers>
      </body>
    </html>
  );
}
