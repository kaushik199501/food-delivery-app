"use client";

import type { MenuItem } from "@fd/api-client";
import { groupRule, initialPicks, missingGroups, summarise, type Summary, toggleAddon } from "@fd/customer-core/customise";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";

import { Button, Dialog, DishMarks, VegMark } from "./ui";

/** Size and extras for one dish, with the price changing as you choose. */
export function Customise({ item, onClose, onAdd }: { item: MenuItem; onClose: () => void; onAdd: (s: Summary & { variantId?: string }) => void }) {
  const { t, money } = useI18n();
  const [picks, setPicks] = useState(() => initialPicks(item));
  const missing = missingGroups(item, picks);
  const sum = summarise(item, picks);
  return (
    <Dialog
      title={item.name}
      onClose={onClose}
      foot={
        <Button wide disabled={missing.length > 0} onClick={() => onAdd({ ...sum, variantId: picks.variantId })}>
          {missing.length ? t("pick.chooseFirst") : `${t("pick.addItem")}, ${money(sum.pricePaise)}`}
        </Button>
      }
    >
      <DishMarks item={item} />
      {item.variants.length ? (
        <fieldset className="group">
          <legend className="sr">{t("pick.size")}</legend>
          <div className="between" aria-hidden="true">
            <strong>{t("pick.size")}</strong>
            <span className="muted">{t("pick.required")}</span>
          </div>
          {item.variants.map((v) => (
            <label key={v.id} className="option">
              <input type="radio" name="size" checked={picks.variantId === v.id} onChange={() => setPicks({ ...picks, variantId: v.id })} />
              <span className="grow">{v.name}</span>
              <span className="muted">{money(v.price_paise)}</span>
            </label>
          ))}
        </fieldset>
      ) : null}
      {item.addon_groups.map((g) => {
        const rule = groupRule(g.min, g.max);
        const chosen = picks.addons[g.id] ?? [];
        const full = g.max > 1 && chosen.length >= g.max;
        return (
          <fieldset key={g.id} className="group">
            <legend className="sr">{g.name}</legend>
            <div className="between">
              <strong aria-hidden="true">{g.name}</strong>
              <span className={missing.includes(g.id) ? "bad" : "muted"}>{t(rule.key, { n: rule.n, m: rule.m })}</span>
            </div>
            {g.addons.map((a) => {
              const on = chosen.includes(a.id);
              return (
                <label key={a.id} className="option">
                  {/* A single optional extra can be taken off again, so it's a tick box, not a radio button. */}
                  <input
                    type={g.max === 1 && g.min === 1 ? "radio" : "checkbox"}
                    name={g.id}
                    checked={on}
                    disabled={!a.is_available || (full && !on)}
                    onChange={() => setPicks(toggleAddon(item, picks, g.id, a.id))}
                  />
                  <VegMark veg={a.is_veg} />
                  <span className="grow">{a.name}</span>
                  <span className="muted">{!a.is_available ? t("restaurant.unavailable") : a.price_paise ? `+ ${money(a.price_paise)}` : ""}</span>
                </label>
              );
            })}
          </fieldset>
        );
      })}
    </Dialog>
  );
}
