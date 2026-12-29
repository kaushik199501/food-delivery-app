"use client";

import type { NotifyPreferences } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n/format";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useI18n } from "@/lib/i18n";
import { fail } from "@/lib/place";
import { mine, useSession } from "@/lib/session";

import { Account } from "./Account";
import { Retry, Spinner } from "./ui";

type Toggle = Exclude<keyof NotifyPreferences, "locale" | "consent_at">;
const ORDER: [Toggle, MessageKey, MessageKey][] = [
  ["order_push", "web.notifyApp", "notify.orderPushHint"],
  ["order_sms", "notify.orderSms", "notify.orderSmsHint"],
];
const OFFERS: [Toggle, MessageKey][] = [
  ["marketing_push", "notify.offersPush"],
  ["marketing_sms", "notify.offersSms"],
  ["marketing_whatsapp", "notify.offersWhatsapp"],
  ["marketing_email", "notify.offersEmail"],
];

export function Notifications() {
  const { t } = useI18n();
  return (
    <Account title={t("notify.title")}>
      <Switches />
    </Account>
  );
}

/** Order updates are on. Offers stay off until switched on here: that is the consent. */
function Switches() {
  const { t, locale } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const key = ["notify-prefs"];
  const prefs = useQuery({
    queryKey: key,
    meta: mine,
    queryFn: async () => {
      const { data, error } = await api.notify.GET("/v1/notify/preferences");
      if (error) fail(error);
      return data;
    },
  });
  const save = useMutation({
    mutationFn: async (change: Partial<Record<Toggle, boolean>>) => {
      const { data, error } = await api.notify.PUT("/v1/notify/preferences", { body: { ...change, locale } });
      if (error) fail(error);
      return data;
    },
    onMutate: async (change) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<NotifyPreferences>(key);
      if (before) qc.setQueryData<NotifyPreferences>(key, { ...before, ...change });
      return { before };
    },
    onError: (_e, _c, ctx) => {
      if (ctx?.before) qc.setQueryData(key, ctx.before);
    },
    onSuccess: (data) => qc.setQueryData(key, data),
  });
  const p = prefs.data;
  if (prefs.isError && !p) return <Retry onRetry={() => void prefs.refetch()} />;
  if (!p) return <Spinner />;
  const row = (k: Toggle, label: MessageKey, hint?: MessageKey) => (
    <label key={k} className="between" style={{ minHeight: 56, cursor: "pointer" }}>
      <span>
        {t(label)}
        {hint ? <small className="muted" style={{ display: "block" }}>{t(hint)}</small> : null}
      </span>
      <input type="checkbox" role="switch" className="switch" checked={!!p[k]} onChange={(e) => save.mutate({ [k]: e.target.checked })} />
    </label>
  );
  return (
    <>
      <section className="section">
        <h2>{t("notify.orderSection")}</h2>
        {ORDER.map(([k, l, h]) => row(k, l, h))}
      </section>
      <section className="section">
        <h2>{t("notify.offersSection")}</h2>
        <p className="muted">{t("notify.offersHint")}</p>
        {OFFERS.map(([k, l]) => row(k, l))}
      </section>
      {save.isError ? (
        <p className="bad" role="alert">
          {t("common.error")}
        </p>
      ) : null}
    </>
  );
}
