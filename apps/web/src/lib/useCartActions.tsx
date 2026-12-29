"use client";

import type { MenuItem } from "@fd/api-client";
import { type CartRestaurant, cartRules, type NewLine } from "@fd/customer-core/cart";
import { needsSheet } from "@fd/customer-core/customise";
import { useRouter } from "next/navigation";
import { useState, type ReactNode } from "react";

import { Customise } from "@/components/Customise";
import { Button, Dialog } from "@/components/ui";

import { useCart } from "./cart";
import { useI18n } from "./i18n";

type Ask = { kind: "pick"; item: MenuItem } | { kind: "repeat"; item: MenuItem; key: string; options: string } | { kind: "replace"; line: NewLine } | null;

/**
 * Adding a dish, with the questions that may come first: its size and
 * extras, "same as last time?", or "start a new cart?". Render `dialogs`.
 */
export function useCartActions(r: CartRestaurant): { add: (item: MenuItem) => void; remove: (item: MenuItem) => void; dialogs: ReactNode } {
  const { t } = useI18n();
  const router = useRouter();
  const [ask, setAsk] = useState<Ask>(null);
  const close = () => setAsk(null);

  function addLine(line: NewLine) {
    if (cartRules.needsReplace(useCart.getState(), r.id)) setAsk({ kind: "replace", line });
    else {
      useCart.getState().add(r, line);
      close();
    }
  }
  function add(item: MenuItem) {
    if (!needsSheet(item)) return addLine({ itemId: item.id, name: item.name, pricePaise: item.price_paise, isVeg: item.is_veg });
    const last = cartRules.linesOf(useCart.getState(), item.id).at(-1);
    setAsk(last ? { kind: "repeat", item, key: last.key, options: last.options } : { kind: "pick", item });
  }
  function remove(item: MenuItem) {
    const lines = cartRules.linesOf(useCart.getState(), item.id);
    if (lines.length === 1) useCart.getState().remove(lines[0]!.key);
    else router.push("/cart"); // several choices: pick which one in the cart
  }

  const dialogs =
    ask?.kind === "pick" ? (
      <Customise
        item={ask.item}
        onClose={close}
        onAdd={(s) => addLine({ itemId: ask.item.id, name: ask.item.name, pricePaise: s.pricePaise, isVeg: s.isVeg, variantId: s.variantId, addonIds: s.addonIds, options: s.options })}
      />
    ) : ask?.kind === "repeat" ? (
      <Dialog
        title={t("pick.repeatTitle")}
        onClose={close}
        foot={
          <>
            <Button kind="plain" onClick={() => setAsk({ kind: "pick", item: ask.item })}>
              {t("pick.newChoice")}
            </Button>
            <Button
              onClick={() => {
                useCart.getState().increment(ask.key);
                close();
              }}
            >
              {t("pick.repeat")}
            </Button>
          </>
        }
      >
        <p>
          <strong>{ask.item.name}</strong>
          {ask.options ? `, ${ask.options}` : ""}
        </p>
      </Dialog>
    ) : ask?.kind === "replace" ? (
      <Dialog
        title={t("cart.replaceTitle")}
        onClose={close}
        foot={
          <>
            <Button kind="plain" onClick={close}>
              {t("common.cancel")}
            </Button>
            <Button
              onClick={() => {
                useCart.getState().add(r, ask.line);
                close();
              }}
            >
              {t("web.newCart")}
            </Button>
          </>
        }
      >
        <p>{t("cart.replaceBody", { restaurant: useCart.getState().restaurant?.name ?? "" })}</p>
      </Dialog>
    ) : null;

  return { add, remove, dialogs };
}
