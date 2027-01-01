import { type GiftForm, giftProblems } from "@fd/customer-core/orderKinds";
import { cleanPhone, formatPhone } from "@fd/customer-core/validation";

import { Check } from "@/components/Choice";
import { Field, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";

/** Who an order for someone else goes to. */
export function GiftFields({ value: g, onChange, showErrors }: { value: GiftForm; onChange: (g: GiftForm) => void; showErrors: boolean }) {
  const { t } = useI18n();
  const wrong = showErrors ? giftProblems(g) : {};
  const set = (patch: Partial<GiftForm>) => onChange({ ...g, ...patch });
  return (
    <>
      <Field label={t("gift.name")} value={g.name} maxLength={60} onChangeText={(name) => set({ name })} error={wrong.name && t(wrong.name)} />
      <Field
        label={t("gift.phone")}
        value={formatPhone(g.phone)}
        keyboardType="phone-pad"
        onChangeText={(v) => set({ phone: cleanPhone(v) })}
        error={wrong.phone && t(wrong.phone)}
      />
      <T variant="muted">{t("gift.phoneHint")}</T>
      <Field label={t("gift.message")} value={g.message} maxLength={200} onChangeText={(message) => set({ message })} />
      <T variant="muted">{t("gift.messageHint")}</T>
      <Check on={g.hideBill} label={t("gift.hideBill")} hint={t("gift.hideBillHint")} onChange={(hideBill) => set({ hideBill })} />
    </>
  );
}
