"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, type ReactNode } from "react";

import { useSession } from "@/lib/session";

const NAV = [
  { href: "/orders", label: "Orders" },
  { href: "/restaurants", label: "Restaurants" },
  { href: "/alerts", label: "Restaurant alerts" },
  { href: "/applications", label: "Sign-ups" },
  { href: "/zones", label: "Delivery zones" },
  { href: "/banners", label: "Home banners" },
  { href: "/coupons", label: "Coupons" },
  { href: "/payments", label: "Payments" },
  { href: "/finance", label: "Finance" },
  { href: "/support", label: "Support desk" },
  { href: "/reviews", label: "Reviews" },
  { href: "/messages", label: "Messages" },
  { href: "/riders", label: "Riders" },
  { href: "/users", label: "All users" },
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

  return (
    <div className="shell">
      <nav className="side" aria-label="Sections">
        <div className="brand">Admin</div>
        {NAV.map((n) => (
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
      <main className="main">{children}</main>
    </div>
  );
}
