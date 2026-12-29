"use client";

import type { MenuItem } from "@fd/api-client";
import { dietFacts } from "@fd/customer-core/diet";
import type { MessageKey } from "@fd/i18n/format";
import { useEffect, useId, useRef, type ButtonHTMLAttributes, type ComponentProps, type ReactNode } from "react";

import { useI18n } from "@/lib/i18n";

import { Icon } from "./icons";

export function Button({ kind = "main", wide, busy, className = "", children, disabled, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { kind?: "main" | "plain" | "link" | "danger"; wide?: boolean; busy?: boolean }) {
  const { t } = useI18n();
  const cls = kind === "link" ? "link" : `btn ${kind === "main" ? "" : kind}${wide ? " wide" : ""}`;
  return (
    <button type="button" {...rest} disabled={disabled || busy} aria-busy={busy || undefined} className={`${cls} ${className}`.trim()}>
      {busy ? t("common.wait") : children}
    </button>
  );
}

export function Spinner() {
  const { t } = useI18n();
  return (
    <div role="status">
      <div className="spinner" />
      <span className="sr">{t("common.wait")}</span>
    </div>
  );
}

/** Something didn't load: say so, and offer to try again. */
export function Retry({ onRetry }: { onRetry: () => void }) {
  const { t } = useI18n();
  return (
    <div className="stack center page" role="alert">
      <p>{t("common.error")}</p>
      <Button kind="plain" onClick={onRetry}>
        {t("common.retry")}
      </Button>
    </div>
  );
}

export function Field({ label, error, hint, area, ...rest }: ComponentProps<"input"> & { label: string; error?: string | null; hint?: string; area?: boolean }) {
  const id = useId();
  const describedBy = error ? `${id}-e` : hint ? `${id}-h` : undefined;
  const common = { className: "input", "aria-invalid": error ? true : undefined, "aria-describedby": describedBy };
  return (
    <label className="field">
      <span>{label}</span>
      {area ? <textarea {...common} {...(rest as object)} /> : <input {...common} {...rest} />}
      {error ? (
        <small id={`${id}-e`} className="bad" role="alert">
          {error}
        </small>
      ) : hint ? (
        <small id={`${id}-h`} className="muted">
          {hint}
        </small>
      ) : null}
    </label>
  );
}

/** A modal box: the browser traps focus, closes on Escape and gives focus back. */
export function Dialog({ title, onClose, children, foot }: { title: ReactNode; onClose: () => void; children?: ReactNode; foot?: ReactNode }) {
  const { t } = useI18n();
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const d = ref.current;
    if (d && !d.open) d.showModal();
  }, []);
  return (
    <dialog
      ref={ref}
      aria-labelledby={id}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onClick={(e) => {
        if (e.target === ref.current) onClose(); // a click on the backdrop
      }}
    >
      <div className="dlg-head">
        <h2 id={id}>{title}</h2>
        <button type="button" className="icon-btn" aria-label={t("common.close")} onClick={onClose}>
          <Icon name="close" />
        </button>
      </div>
      {children ? <div className="dlg-body">{children}</div> : null}
      {foot ? <div className="dlg-foot">{foot}</div> : null}
    </dialog>
  );
}

/** The Indian veg / non-veg square. Shape differs too, not only colour. */
export function VegMark({ veg }: { veg: boolean }) {
  const { t } = useI18n();
  const c = veg ? "var(--leaf)" : "var(--chilli)";
  return (
    <svg className="veg" viewBox="0 0 16 16" role="img" aria-label={veg ? t("restaurant.veg") : t("restaurant.nonVeg")}>
      <rect x="1" y="1" width="14" height="14" rx="2" fill="#fff" stroke={c} strokeWidth="2" />
      {veg ? <circle cx="8" cy="8" r="3.5" fill={c} /> : <path d="M8 4l4 7.5H4Z" fill={c} />}
    </svg>
  );
}

/** Small facts under a dish name: egg, spice, allergens. */
export function DishMarks({ item }: { item: Pick<MenuItem, "contains_egg" | "spice_level" | "allergens" | "is_veg" | "calories" | "protein_g" | "diet_tags"> }) {
  const { t } = useI18n();
  const parts: string[] = [];
  if (item.contains_egg) parts.push(t("dish.egg"));
  if (item.spice_level > 0) parts.push(t(`dish.spice.${item.spice_level}` as MessageKey));
  if (item.allergens.length) parts.push(`${t("dish.contains")} ${item.allergens.map((a) => t(`allergen.${a}` as MessageKey)).join(", ")}`);
  parts.push(...dietFacts(t, item));
  if (!parts.length) return null;
  return (
    <p className="facts muted small">
      {parts.map((p) => (
        <span key={p}>{p}</span>
      ))}
    </p>
  );
}

/** "Add" turns into − 1 +. The cart is on this device, so it changes at once. */
export function QtyStepper({ qty, name, onAdd, onRemove, disabled, max = 20 }: { qty: number; name: string; onAdd: () => void; onRemove: () => void; disabled?: boolean; max?: number }) {
  const { t } = useI18n();
  if (qty === 0) {
    return (
      <button type="button" className="add" disabled={disabled} onClick={onAdd} aria-label={`${disabled ? t("restaurant.unavailable") : t("restaurant.add")}: ${name}`}>
        {disabled ? t("restaurant.unavailable") : t("restaurant.add")}
      </button>
    );
  }
  return (
    <span className="stepper">
      <button type="button" onClick={onRemove} aria-label={`${t("cart.remove")}: ${name}`}>
        −
      </button>
      <span aria-live="polite">{qty}</span>
      <button type="button" onClick={onAdd} disabled={disabled || qty >= max} aria-label={`${t("cart.add")}: ${name}`}>
        +
      </button>
    </span>
  );
}

/** One of several choices, shown as a chip (a real radio button underneath). */
export function RadioChip({ name, checked, onChange, children }: { name: string; checked: boolean; onChange: () => void; children: ReactNode }) {
  return (
    <label className="chip">
      <input type="radio" name={name} checked={checked} onChange={onChange} />
      {children}
    </label>
  );
}
