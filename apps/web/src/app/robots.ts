import type { MetadataRoute } from "next";

import { siteUrl } from "@/lib/server";

export const dynamic = "force-dynamic"; // the address is only known at run time

export default function robots(): MetadataRoute.Robots {
  return { rules: { userAgent: "*", disallow: ["/api/", "/cart", "/orders", "/account", "/chat", "/login", "/t/", "/g/", "/r/", "/gift"] }, sitemap: `${siteUrl()}/sitemap.xml` };
}
