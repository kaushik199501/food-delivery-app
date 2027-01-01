"use client";

import type { Tracking } from "@fd/api-client";
import { isOpenStatus, slotText, statusKey, stepKey, stepsOf } from "@fd/customer-core/orderKinds";
import { useQuery } from "@tanstack/react-query";

import { useI18n } from "@/lib/i18n";
import { type ApiFailure, fail } from "@/lib/place";
import { useSession } from "@/lib/session";

import { Retry, Spinner, VegMark } from "./ui";

/** What the receiver of an order sent by someone else sees: no login, no address, prices only if allowed. */
export function Follow({ token }: { token: string }) {
  const { t, money, date, locale } = useI18n();
  const { api } = useSession();
  const track = useQuery({
    queryKey: ["track", token],
    refetchInterval: (q) => (q.state.data && isOpenStatus(q.state.data.status) ? 15_000 : false),
    retry: (n, e) => (e as ApiFailure).body?.error?.code !== "not_found" && n < 2,
    queryFn: async (): Promise<Tracking> => {
      const { data, error } = await api.orders.GET("/v1/track/{token}", { params: { path: { token } } });
      if (error) fail(error);
      return data;
    },
  });
  const o = track.data;
  if (!o) {
    if (track.isPending) return <Spinner />;
    if ((track.error as ApiFailure).body?.error?.code === "not_found") return <p className="wrap page">{t("gift.page.gone")}</p>;
    return <Retry onRetry={() => void track.refetch()} />;
  }
  const steps = stepsOf({ fulfilment: "delivery", scheduled_for: o.scheduled_for });
  const reached = steps.indexOf(o.status);
  const open = isOpenStatus(o.status);
  return (
    <div className="wrap page split">
      <div className="stack">
        <div>
          <p className="muted">
            {t("gift.page.title", { name: o.receiver_name })}. {t("gift.page.from", { restaurant: o.restaurant_name })}
          </p>
          <h1 aria-live="polite">{t(statusKey(o.status))}</h1>
          {o.scheduled_for && open ? (
            <p className="strong">{slotText(t, locale, o.scheduled_for)}</p>
          ) : o.arrive_by && open ? (
            <p className="strong">{t("order.arriveBy", { time: date(o.arrive_by, { hour: "numeric", minute: "2-digit" }) })}</p>
          ) : null}
        </div>
        {o.message ? (
          <figure className="gift-note">
            <figcaption>{t("gift.page.note")}</figcaption>
            <blockquote>{o.message}</blockquote>
          </figure>
        ) : null}
        {o.cash_due_paise ? <p className="notice">{t("gift.page.cash", { amount: money(o.cash_due_paise) })}</p> : null}
        {o.delivery_otp ? (
          <div className="otp">
            <span>{t("order.deliveryOtp", { otp: "" }).replace(/[:：]\s*$/, "")}</span>
            <b>{o.delivery_otp}</b>
          </div>
        ) : null}
        {reached >= 0 ? (
          <ol className="steps">
            {steps.map((s, i) => (
              <li key={s} className={i <= reached ? "done" : undefined}>
                <span>{t(stepKey(s))}</span>
              </li>
            ))}
          </ol>
        ) : null}
      </div>
      <aside className="panel">
        <h2>{t("order.items")}</h2>
        <ul className="stack" style={{ gap: 8 }}>
          {o.items.map((i, n) => (
            <li key={n}>
              <VegMark veg={i.is_veg} /> {i.quantity} × {i.name}
              {i.options ? <span className="muted small"> {i.options.split(" · ").join(", ")}</span> : null}
            </li>
          ))}
        </ul>
        {o.total_paise !== undefined ? (
          <div className="between strong">
            <span>{t("order.bill")}</span>
            <span>{money(o.total_paise)}</span>
          </div>
        ) : null}
        <p className="muted small">{t("order.code", { code: o.code })}</p>
      </aside>
    </div>
  );
}
