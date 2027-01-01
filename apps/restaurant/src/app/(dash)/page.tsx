"use client";

import type { Order, OrderStatus } from "@fd/api-client";
import { slotTimes } from "@fd/customer-core/orderKinds";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";

import { acceptLeft, applyChange, columns, isLate, minutesSince, newArrivals, PREP_CHOICES, REJECT_REASONS, type Column, type RejectReason } from "@/lib/board";
import { useI18n } from "@/lib/i18n";
import { useOrderUpdates } from "@/lib/realtime";
import { useRestaurant } from "@/lib/restaurant";
import { useSession } from "@/lib/session";
import { chime, enableSound, soundEnabled } from "@/lib/sound";
import { useOps } from "@/lib/useOps";

type Change = { id: string; to: OrderStatus; prep?: number; reason?: string; otp?: string };

export default function BoardPage() {
  const { api } = useSession();
  const { t } = useI18n();
  const restaurant = useRestaurant();
  const qc = useQueryClient();
  const key = ["board", restaurant.id];
  const [now, setNow] = useState(() => Date.now());
  // Browsers block audio until the user taps something, so every visit starts muted.
  const [sound, setSound] = useState(soundEnabled);

  useEffect(() => {
    const i = setInterval(() => setNow(Date.now()), 15_000);
    return () => clearInterval(i);
  }, []);

  const onOrder = useCallback(() => void qc.invalidateQueries({ queryKey: ["board", restaurant.id] }), [qc, restaurant.id]);
  const { connected } = useOrderUpdates(onOrder);

  const board = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/restaurants/{restaurantID}/orders/open", {
        params: { path: { restaurantID: restaurant.id } },
      });
      if (error || !data) throw new Error("board");
      return data.orders;
    },
    // Pushes do the work; polling is the safety net (faster when the socket is down).
    refetchInterval: connected ? 60_000 : 10_000,
  });
  const orders = board.data ?? [];
  const acceptMinutes = useOps(restaurant.id).data?.accept_minutes;

  // Chime and flash the tab title for orders the kitchen hasn't seen yet.
  const seen = useRef<Set<string> | null>(null);
  useEffect(() => {
    if (!board.data) return;
    if (seen.current === null) {
      seen.current = new Set(board.data.map((o) => o.id)); // don't ring for what was already there on load
      return;
    }
    const fresh = newArrivals(seen.current, board.data);
    for (const id of fresh) seen.current.add(id);
    if (fresh.length > 0) chime();
  }, [board.data]);
  const waiting = orders.filter((o) => o.status === "placed").length;
  useEffect(() => {
    document.title = waiting > 0 ? `(${waiting}) ${t("rest.title.new")}` : t("rest.title.board");
  }, [waiting, t]);

  const change = useMutation({
    mutationFn: async (c: Change) => {
      const path = { params: { path: { id: c.id } } };
      const res =
        c.to === "accepted"
          ? await api.orders.POST("/v1/orders/{id}/accept", { ...path, body: { prep_minutes: c.prep ?? 20 } })
          : c.to === "rejected"
            ? await api.orders.POST("/v1/orders/{id}/reject", { ...path, body: { reason: c.reason ?? "other" } })
            : c.to === "ready"
              ? await api.orders.POST("/v1/orders/{id}/ready", path)
              : await api.orders.POST("/v1/orders/{id}/handover", { ...path, body: { otp: c.otp ?? "" } });
      if (res.error) throw Object.assign(new Error(res.error.error.message), { code: res.error.error.code });
    },
    // Optimistic: move the card now, put it back if the server says no.
    onMutate: async (c) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<Order[]>(key);
      qc.setQueryData<Order[]>(key, (old) => applyChange(old ?? [], c.id, c.to, c.prep));
      return { before };
    },
    onError: (_e, _c, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });
  const failure = change.error as (Error & { code?: string }) | null;

  const cols = columns(orders);
  const titles: Record<Column, string> = { new: t("rest.col.new"), preparing: t("rest.col.preparing"), ready: t("rest.col.ready") };
  const emptyText: Record<Column, string> = { new: t("rest.empty.new"), preparing: t("rest.empty.preparing"), ready: t("rest.empty.ready") };

  return (
    <>
      {!sound && (
        <div className="banner banner-warn" style={{ display: "flex", gap: 12, alignItems: "center" }}>
          {t("rest.sound.off")}
          <button className="btn btn-small" onClick={() => setSound(enableSound())}>
            {t("rest.sound.on")}
          </button>
        </div>
      )}
      {failure && (
        <div className="banner banner-warn" role="alert">
          {failure.code === "wrong_otp" ? t("rest.handover.wrong") : failure.code === "invalid_transition" ? t("rest.changed") : t("common.error")}
        </div>
      )}
      <p className="muted" style={{ margin: "8px 16px 0", fontSize: 13 }}>
        <span className={connected ? "dot" : "dot off"} /> {connected ? t("rest.live") : t("rest.reconnecting")}
      </p>
      <div className="board">
        {(Object.keys(cols) as Column[]).map((col) => (
          <section className="col" key={col} aria-label={titles[col]}>
            <h2>
              {titles[col]} <span className="count">{cols[col].length}</span>
            </h2>
            {board.isLoading && <div className="empty">{t("common.wait")}</div>}
            {!board.isLoading && cols[col].length === 0 && <div className="empty">{emptyText[col]}</div>}
            {cols[col].map((o) => (
              <OrderCard key={o.id} order={o} now={now} acceptMinutes={acceptMinutes} busy={change.isPending && change.variables?.id === o.id} onChange={(c) => change.mutate(c)} />
            ))}
          </section>
        ))}
      </div>
    </>
  );
}

function OrderCard({
  order: o,
  now,
  acceptMinutes,
  busy,
  onChange,
}: {
  order: Order;
  now: number;
  acceptMinutes?: number;
  busy: boolean;
  onChange: (c: Change) => void;
}) {
  const { t, money, locale } = useI18n();
  const pickup = o.fulfilment === "pickup";
  const party = !!o.party_id;
  const bring = o.fulfilment === "restaurant"; // a party the restaurant takes there itself
  // A pickup order goes to the customer, so there is no rider to wait for.
  const byCode = pickup || bring;
  const canHand = byCode || !!o.rider_id;
  const [prep, setPrep] = useState<number>(o.prep_time_minutes ?? 20);
  const [rejecting, setRejecting] = useState(false);
  const [reason, setReason] = useState<RejectReason>("items_unavailable");
  const [otp, setOtp] = useState("");
  const late = isLate(o, now);
  const age = o.status === "placed" ? minutesSince(o.placed_at, now) : minutesSince(o.accepted_at ?? o.placed_at, now);
  // The order is rejected for the kitchen (and refunded) if nobody accepts in time.
  const left = acceptLeft(o, now, acceptMinutes);

  return (
    <article className={`card${o.status === "placed" ? " new" : ""}${late ? " late" : ""}`} aria-busy={busy}>
      <div className="card-head">
        <span className="code">{o.code}</span>
        <span className={late ? "age late" : "age"}>
          {o.status === "accepted" && o.prep_time_minutes
            ? t("rest.card.cooking", { minutes: age, prep: o.prep_time_minutes })
            : t("rest.card.ago", { minutes: age })}
        </span>
      </div>
      {left !== null && (
        <p className={left <= 3 ? "countdown urgent" : "countdown"}>
          {left > 0 ? t("rest.card.acceptLeft", { minutes: left }) : t("rest.card.acceptNow")}
        </p>
      )}
      {(pickup || o.scheduled_for || o.hide_bill || party) && (
        <div className="meta">
          {party && <strong className="pill pill-warn">{t("party.r.badge")}</strong>}
          {o.scheduled_for && <strong className="pill">{t("rest.card.for", { time: slotTimes(locale, o.scheduled_for).from })}</strong>}
          {pickup && <span className="pill">{t("rest.card.pickup")}</span>}
          {o.hide_bill && <span className="pill pill-cod">{t("rest.card.hideBill")}</span>}
        </div>
      )}
      {bring && o.status !== "ready" && <p className="note">{t("party.r.bring", { address: o.delivery_address ?? "" })}</p>}
      <ul className="items">
        {o.items.map((l, n) => (
          <li key={`${l.item_id}-${n}`}>
            <span className={l.is_veg ? "veg" : "veg non"} aria-label={l.is_veg ? t("restaurant.veg") : t("restaurant.nonVeg")} />
            <span className="qty">{l.quantity}×</span>
            <span>
              {l.name}
              {/* The kitchen must see the size and extras to cook it right. */}
              {l.options && <span className="line-options">{l.options}</span>}
              {/* Group orders are packed person by person. */}
              {l.for_name && <span className="line-options">{t("group.for", { name: l.for_name })}</span>}
            </span>
          </li>
        ))}
      </ul>
      {o.delivery_note && <p className="note">{o.delivery_note}</p>}
      <div className="meta">
        <span className={o.payment_method === "cod" ? "pill pill-cod" : "pill"}>{o.payment_method === "cod" ? t("rest.card.cod") : t("rest.card.paid")}</span>
        <span>{t("rest.card.items", { amount: money(o.bill.items_total_paise) })}</span>
        {o.bill.restaurant_discount_paise > 0 && (
          <span className="pill">{t("rest.card.offer", { code: o.bill.coupon_code ?? "", amount: money(o.bill.restaurant_discount_paise) })}</span>
        )}
      </div>

      {o.status === "placed" && !rejecting && (
        <>
          <div className="chips" role="group" aria-label={t("rest.card.prepLabel")}>
            {PREP_CHOICES.map((m) => (
              <button key={m} className="btn btn-small btn-chip" aria-pressed={prep === m} onClick={() => setPrep(m)}>
                {t("rest.card.minutes", { minutes: m })}
              </button>
            ))}
          </div>
          <div className="actions">
            <button className="btn btn-ok" disabled={busy} onClick={() => onChange({ id: o.id, to: "accepted", prep })}>
              {t("rest.card.accept", { minutes: prep })}
            </button>
            <button className="btn btn-danger" disabled={busy} onClick={() => setRejecting(true)}>
              {t("rest.card.reject")}
            </button>
          </div>
        </>
      )}

      {o.status === "placed" && rejecting && (
        <div>
          <div className="field">
            <label htmlFor={`reason-${o.id}`}>{t("rest.reject.why")}</label>
            <select id={`reason-${o.id}`} value={reason} onChange={(e) => setReason(e.target.value as RejectReason)}>
              {REJECT_REASONS.map((r) => (
                <option key={r} value={r}>
                  {t(`rest.reject.${r}`)}
                </option>
              ))}
            </select>
          </div>
          <div className="actions">
            <button className="btn btn-danger" disabled={busy} onClick={() => onChange({ id: o.id, to: "rejected", reason })}>
              {t("rest.reject.confirm")}
            </button>
            <button className="btn" onClick={() => setRejecting(false)}>
              {t("common.cancel")}
            </button>
          </div>
        </div>
      )}

      {o.status === "accepted" && (
        <button className="btn btn-primary" style={{ width: "100%" }} disabled={busy} onClick={() => onChange({ id: o.id, to: "ready" })}>
          {t("rest.card.ready")}
        </button>
      )}

      {o.status === "ready" && (
        <>
          <p className="muted" style={{ margin: "0 0 8px" }}>
            {bring ? t("party.r.bring", { address: o.delivery_address ?? "" }) : pickup ? t("rest.card.waitingCustomer") : o.rider_id ? t("rest.card.riderComing") : t("rest.card.findingRider")}
          </p>
          <form
            className="otp"
            onSubmit={(e) => {
              e.preventDefault();
              onChange({ id: o.id, to: "picked_up", otp });
            }}
          >
            <label className="sr-only" htmlFor={`otp-${o.id}`}>
              {t(byCode ? "rest.collect.label" : "rest.handover.label")}
            </label>
            <input
              id={`otp-${o.id}`}
              inputMode="numeric"
              maxLength={4}
              placeholder="0000"
              value={otp}
              onChange={(e) => setOtp(e.target.value.replace(/\D/g, ""))}
              disabled={!canHand}
            />
            <button className="btn btn-ok" disabled={busy || otp.length !== 4 || !canHand}>
              {t("rest.handover.button")}
            </button>
          </form>
          <p className="muted" style={{ fontSize: 13, margin: "6px 0 0" }}>
            {t(byCode ? "rest.collect.hint" : "rest.handover.hint")}
          </p>
        </>
      )}
    </article>
  );
}
