"use client";

import { cartRules } from "@fd/customer-core/cart";
import Link from "next/link";

import { useCartView } from "@/lib/cart";
import { useI18n } from "@/lib/i18n";

/** On a phone: what's in the cart, always one tap from checkout. */
export function CartBar({ menuOnly }: { menuOnly?: boolean }) {
  const { t, money } = useI18n();
  const cart = useCartView();
  const count = cartRules.count(cart);
  if (!count && !cart.group) return null;
  return (
    <Link href={cart.group ? `/g/${cart.group}` : "/cart"} className={menuOnly ? "cart-bar menu-only" : "cart-bar"}>
      <span>
        {t("cart.items", { count })}, {money(cartRules.subtotalPaise(cart))}
      </span>
      <span>{t(cart.group ? "group.title" : "cart.viewCart")}</span>
    </Link>
  );
}
