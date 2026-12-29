"use client";

import { useCart, useCartView } from "@/lib/cart";
import { useI18n } from "@/lib/i18n";

import { QtyStepper, VegMark } from "./ui";

export function CartLines() {
  const { money } = useI18n();
  const { items } = useCartView();
  const increment = useCart((s) => s.increment);
  const remove = useCart((s) => s.remove);
  return (
    <ul>
      {items.map((i) => (
        <li key={i.key} className="cart-line">
          <VegMark veg={i.isVeg} />
          <span>
            {i.name}
            {i.options ? <span className="muted small"> {i.options.split(" · ").join(", ")}</span> : null}
          </span>
          <span />
          <span className="ctl">
            <QtyStepper qty={i.quantity} name={i.name} onAdd={() => increment(i.key)} onRemove={() => remove(i.key)} />
            <strong>{money(i.pricePaise * i.quantity)}</strong>
          </span>
        </li>
      ))}
    </ul>
  );
}
