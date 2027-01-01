"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import type { ReactNode } from "react";

import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";

import { NeedLogin } from "./NeedLogin";
import { Button } from "./ui";

const LINKS = [
  ["/orders", "home.yourOrders"],
  ["/account/parties", "party.title"],
  ["/account/favourites", "fav.title"],
  ["/account/addresses", "address.title"],
  ["/account/membership", "member.title"],
  ["/account/wallet", "wallet.title"],
  ["/account/gift-cards", "giftcard.title"],
  ["/account/invite", "invite.title"],
  ["/account/notifications", "notify.title"],
  ["/account/privacy", "privacy.title"],
  ["/chat/support", "help.open"],
] as const;

/** Your orders and settings, with links between them. */
export function Account({ title, children }: { title: string; children: ReactNode }) {
  const { t } = useI18n();
  const { logout } = useSession();
  const router = useRouter();
  const path = usePathname();
  return (
    <NeedLogin>
      <div className="wrap page account">
        <nav aria-label={t("web.account")}>
          {LINKS.map(([href, key]) => (
            <Link key={href} href={href} aria-current={path === href ? "page" : undefined}>
              {t(key)}
            </Link>
          ))}
          <Button
            kind="link"
            className="nowrap"
            style={{ paddingInline: 16 }}
            onClick={() => {
              router.push("/");
              void logout();
            }}
          >
            {t("auth.logout")}
          </Button>
        </nav>
        <div className="stack">
          <h1>{title}</h1>
          {children}
        </div>
      </div>
    </NeedLogin>
  );
}
