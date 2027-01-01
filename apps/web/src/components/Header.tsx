"use client";

import { cartRules } from "@fd/customer-core/cart";
import { localeNames, locales, type Locale } from "@fd/i18n/format";
import Link from "next/link";
import { usePathname } from "next/navigation";

import { useCartView } from "@/lib/cart";
import { config } from "@/lib/config";
import { useI18n } from "@/lib/i18n";
import { usePlace } from "@/lib/place";
import { useSession } from "@/lib/session";
import { loginPath } from "@/lib/urls";

import { Icon } from "./icons";

export function Header() {
  const { t } = useI18n();
  const { place, setPicking } = usePlace();
  const { ready, signedIn } = useSession();
  const path = usePathname();
  const count = cartRules.count(useCartView());
  return (
    <header className="header">
      <div className="wrap header-in">
        <Link href="/" className="brand">
          {config.brand}
        </Link>
        <button type="button" className="place" onClick={() => setPicking(true)}>
          <Icon name="pin" />
          <span>
            <span className="small">{t("home.deliverTo")}</span>
            <strong className="clip">{place.label}</strong>
          </span>
          <Icon name="down" size={18} />
        </button>
        {path === "/search" ? (
          <span />
        ) : (
          <Link href="/search" className="search-link" role="search">
            <Icon name="search" />
            <span className="clip">{t("search.placeholder")}</span>
          </Link>
        )}
        <nav className="head-links" aria-label={t("web.account")}>
          <Language />
          {!ready || signedIn ? (
            <Link href="/orders" className="head-link">
              <Icon name="user" />
              <span className="lbl">{t("web.account")}</span>
            </Link>
          ) : (
            <Link href={loginPath(path)} className="head-link">
              <Icon name="user" />
              <span className="lbl">{t("web.login")}</span>
            </Link>
          )}
          <Link href="/cart" className="head-link">
            <Icon name="bag" />
            <span className="lbl">{t("web.cart")}</span>
            {count ? (
              <span className="count" aria-label={t("cart.items", { count })}>
                {count}
              </span>
            ) : null}
          </Link>
        </nav>
      </div>
    </header>
  );
}

export function Footer() {
  const { t } = useI18n();
  return (
    <footer className="footer">
      <div className="wrap between" style={{ flexWrap: "wrap" }}>
        <p>{t("web.footer")}</p>
        <Language />
        {config.partnerUrl ? (
          <a className="link" href={config.partnerUrl}>
            {t("web.partner")}
          </a>
        ) : null}
      </div>
    </footer>
  );
}

function Language() {
  const { t, locale, setLocale } = useI18n();
  return (
    <select className="lang" aria-label={t("common.language")} value={locale} onChange={(e) => setLocale(e.target.value as Locale)}>
      {locales.map((l) => (
        <option key={l} value={l}>
          {localeNames[l]}
        </option>
      ))}
    </select>
  );
}
