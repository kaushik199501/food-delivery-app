"use client";

import { type GiftForm, giftProblems } from "@fd/customer-core/orderKinds";
import { cleanPhone, formatPhone } from "@fd/customer-core/validation";

import { useI18n } from "@/lib/i18n";

import { Field } from "./ui";

/** Who an order for someone else goes to. */
export function GiftFields({ value: g, onChange, showErrors }: { value: GiftForm; onChange: (g: GiftForm) => void; showErrors: boolean }) {
  const { t } = useI18n();
  const wrong = showErrors ? giftProblems(g) : {};
  const set = (patch: Partial<GiftForm>) => onChange({ ...g, ...patch });
  return (
    <div className="stack">
      <Field label={t("gift.name")} value={g.name} maxLength={60} autoComplete="off" error={wrong.name && t(wrong.name)} onChange={(e) => set({ name: e.target.value })} />
      <Field
        label={t("gift.phone")}
        type="tel"
        inputMode="numeric"
        autoComplete="off"
        value={formatPhone(g.phone)}
        hint={t("gift.phoneHint")}
        error={wrong.phone && t(wrong.phone)}
        onChange={(e) => set({ phone: cleanPhone(e.target.value) })}
      />
      <Field area label={t("gift.message")} value={g.message} maxLength={200} hint={t("gift.messageHint")} onChange={(e) => set({ message: e.target.value })} />
      <label className="option" style={{ alignItems: "start" }}>
        <input type="checkbox" checked={g.hideBill} onChange={(e) => set({ hideBill: e.target.checked })} />
        <span>
          {t("gift.hideBill")}
          <br />
          <small className="muted">{t("gift.hideBillHint")}</small>
        </span>
      </label>
    </div>
  );
}
