"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, type ReactNode } from "react";

import { canOpen, homeFor } from "@/lib/access";
import { useSession } from "@/lib/session";

const NAV = [
  { href: "/orders", label: "Orders" },
  { href: "/analytics", label: "Analytics" },
  { href: "/parties", label: "Party orders" },
  { href: "/live", label: "Live map" },
  { href: "/restaurants", label: "Restaurants" },
  { href: "/alerts", label: "Restaurant alerts" },
  { href: "/applications", label: "Sign-ups" },
  { href: "/zones", label: "Delivery zones" },
  { href: "/banners", label: "Home banners" },
  { href: "/coupons", label: "Coupons" },
  { href: "/ads", label: "Ads" },
  { href: "/membership", label: "Membership" },
  { href: "/referrals", label: "Invites" },
  { href: "/gift-cards", label: "Gift cards" },
  { href: "/payments", label: "Payments" },
  { href: "/finance", label: "Finance" },
  { href: "/support", label: "Support desk" },
  { href: "/fraud", label: "Fraud checks" },
  { href: "/reviews", label: "Reviews" },
  { href: "/messages", label: "Messages" },
  { href: "/riders", label: "Riders" },
  { href: "/shifts", label: "Shifts and extra pay" },
  { href: "/users", label: "All users" },
  { href: "/staff", label: "Staff" },
  { href: "/audit", label: "Audit log" },
  { href: "/flags", label: "Feature flags" },
  { href: "/breaches", label: "Breach log" },
  { href: "/settings", label: "Settings" },
];

export default function AdminLayout({ children }: { children: ReactNode }) {
  const { session, tokens, ready } = useSession();
  const router = useRouter();
  const path = usePathname();

  useEffect(() => {
    if (ready && !tokens) router.replace("/login");
  }, [ready, tokens, router]);

  if (!ready || !tokens) return <p className="page muted">Please wait…</p>;
  // Staff see only the areas their role covers (#30); the server enforces it too.
  const roles = tokens.user.roles;
  const nav = NAV.filter((n) => canOpen(roles, n.href));
  const section = NAV.find((n) => path.startsWith(n.href));
  const blocked = section && !canOpen(roles, section.href);

  return (
    <div className="shell">
      <nav className="side" aria-label="Sections">
        <div className="brand">Admin</div>
        {nav.map((n) => (
          <Link key={n.href} href={n.href} aria-current={path.startsWith(n.href) ? "page" : undefined}>
            {n.label}
          </Link>
        ))}
        <div className="side-foot">
          <span className="muted">{tokens.user.full_name}</span>
          <button className="btn btn-small" onClick={() => void session.logout().then(() => router.replace("/login"))}>
            Log out
          </button>
        </div>
      </nav>
      <main className="main">
        {blocked ? (
          <>
            <h1>{section.label}</h1>
            <p className="muted">
              Your staff role doesn&apos;t cover this page. Ask an admin if you need it.{" "}
              <Link href={homeFor(roles, nav.map((n) => n.href))}>Go to your pages</Link>
            </p>
          </>
        ) : (
          children
        )}
      </main>
    </div>
  );
}
