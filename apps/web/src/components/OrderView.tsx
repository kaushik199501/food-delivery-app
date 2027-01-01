"use client";

import type { Order, OrderStatus } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { timeLeft } from "@fd/customer-core/payments";
import { directionsUrl, hasRider, isOpenStatus as isOpen, slotText, statusKey, stepKey, stepsOf } from "@fd/customer-core/orderKinds";
import { reasonText } from "@fd/customer-core/reasons";
import { distanceM, etaMinutes } from "@fd/customer-core/tracking";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useEffect, useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useOrder, useReorder } from "@/lib/orders";
import { goPay } from "@/lib/payments";
import { type ApiFailure, fail } from "@/lib/place";
import { useShare } from "@/lib/share";
import { useSocket } from "@/lib/realtime";
import { mine, useSession } from "@/lib/session";

import { BillDetails } from "./BillDetails";
import { NeedLogin } from "./NeedLogin";
import { SlotPicker } from "./SlotPicker";
import { TrackMap } from "./TrackMap";
import { Button, Dialog, Retry, Spinner, VegMark } from "./ui";

const CLOCK = { hour: "numeric", minute: "2-digit" } as const;

export function OrderView({ id }: { id: string }) {
  return (
    <NeedLogin>
      <Live id={id} />
    </NeedLogin>
  );
}

/**
 * Live order status. Changes and the rider's position arrive over the socket;
 * polling (5 s without the socket, 30 s with it) is the safety net.
 */
function Live({ id }: { id: string }) {
  const { t } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const [ping, setPing] = useState<{ lat: number; lng: number } | null>(null);
  const [joined, setJoined] = useState(false);
  const order = useOrder(id, (o) => (isOpen(o.status) ? (joined ? 30_000 : 5000) : false));
  const o = order.data;

  useSocket(!o || isOpen(o.status), (s) => {
    const refresh = () => {
      void qc.invalidateQueries({ queryKey: ["order", id], exact: true });
      void qc.invalidateQueries({ queryKey: ["orders"] });
    };
    s.on("connect", () => {
      s.emit("order:watch", { order_id: id }, (ack: { ok: boolean }) => setJoined(ack?.ok === true));
      refresh(); // catch up on anything missed
    });
    s.on("disconnect", () => setJoined(false));
    s.on("order:updated", (u: { order_id: string }) => u.order_id === id && refresh());
    s.on("rider:location", (p: { order_id: string; lat: number; lng: number }) => p.order_id === id && setPing({ lat: p.lat, lng: p.lng }));
  });

  // Back from the payment page: our server says how it went.
  const [checking, setChecking] = useState(false);
  const [payMsg, setPayMsg] = useState<string | null>(null);
  useEffect(() => {
    if (!new URLSearchParams(window.location.search).has("paid")) return;
    window.history.replaceState(null, "", window.location.pathname);
    void (async () => {
      setChecking(true);
      const { data } = await api.orders.POST("/v1/orders/{id}/payment-check", { params: { path: { id } } }).catch(() => ({ data: undefined }));
      if (data) qc.setQueryData(["order", id], data);
      if (data?.status === "awaiting_payment") setPayMsg(t("order.paymentFailed"));
      setChecking(false);
    })();
  }, [api, id, qc, t]);

  if (order.isError && !o) {
    if ((order.error as ApiFailure).body?.error?.code === "not_found") return <p className="wrap page">{t("web.notFoundBody")}</p>;
    return <Retry onRetry={() => void order.refetch()} />;
  }
  if (!o || checking) {
    return (
      <div className="center page">
        <Spinner />
        {checking ? <p>{t("web.checkingPayment")}</p> : null}
      </div>
    );
  }
  return <View o={o} ping={ping} live={joined} payMsg={payMsg} setPayMsg={setPayMsg} />;
}

function View({
  o,
  ping,
  live,
  payMsg,
  setPayMsg,
}: {
  o: Order;
  ping: { lat: number; lng: number } | null;
  live: boolean;
  payMsg: string | null;
  setPayMsg: (m: string | null) => void;
}) {
  const { t, money, distance, date, locale } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const [asking, setAsking] = useState(false);
  const [moving, setMoving] = useState(false);
  const { share, copied } = useShare();
  const [problem, setProblem] = useState<string | null>(null);
  const again = useReorder();
  const id = o.id;

  // Where the rider is now; pushes keep it fresh between these reads.
  const rider = useQuery({
    queryKey: ["order", id, "rider", o.rider_id], // asked again the moment a rider takes it
    meta: mine,
    enabled: hasRider(o),
    refetchInterval: live ? 60_000 : 10_000,
    queryFn: async () => (await api.dispatch.GET("/v1/dispatch/orders/{orderID}/rider", { params: { path: { orderID: id } } })).data ?? null,
  }).data;
  const at = ping ?? (rider?.lat !== undefined && rider.lng !== undefined ? { lat: rider.lat, lng: rider.lng } : null);

  // The page changes at once and goes back if the server says no.
  const optimistic = (patch: Partial<Order>) => ({
    onMutate: async () => {
      setProblem(null);
      await qc.cancelQueries({ queryKey: ["order", id], exact: true });
      const prev = qc.getQueryData<Order>(["order", id]);
      if (prev) qc.setQueryData<Order>(["order", id], { ...prev, ...patch });
      return { prev };
    },
    onError: (e: Error, _v: unknown, ctx: { prev?: Order } | undefined) => {
      if (ctx?.prev) qc.setQueryData(["order", id], ctx.prev);
      setProblem(t(errorKey((e as ApiFailure).body)));
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["order", id], exact: true });
      void qc.invalidateQueries({ queryKey: ["orders"] });
      void qc.invalidateQueries({ queryKey: ["wallet"] });
    },
  });
  const cancel = useMutation({
    mutationFn: async (refundTo: "source" | "wallet" | undefined) => {
      const { error } = await api.orders.POST("/v1/orders/{id}/cancel", {
        params: { path: { id } },
        body: { reason: t("order.cancelReason"), ...(refundTo ? { refund_to: refundTo } : {}) },
      });
      if (error) fail(error);
    },
    ...optimistic({ status: "cancelled" }),
  });
  const payCash = useMutation({
    mutationFn: async () => {
      const { error } = await api.orders.POST("/v1/orders/{id}/pay-cash", { params: { path: { id } } });
      if (error) fail(error);
    },
    ...optimistic({ status: o.scheduled_for ? "scheduled" : "placed", payment_method: "cod" }),
  });
  const move = useMutation({
    mutationFn: async (scheduled_for: string) => {
      const { error } = await api.orders.POST("/v1/orders/{id}/schedule", { params: { path: { id } }, body: { scheduled_for } });
      if (error) fail(error);
    },
    onMutate: async (scheduled_for: string) => {
      setProblem(null);
      await qc.cancelQueries({ queryKey: ["order", id], exact: true });
      const prev = qc.getQueryData<Order>(["order", id]);
      if (prev) qc.setQueryData<Order>(["order", id], { ...prev, scheduled_for });
      return { prev };
    },
    onError: (e: Error, _v, ctx) => {
      if (ctx?.prev) qc.setQueryData(["order", id], ctx.prev);
      setProblem(t(errorKey((e as ApiFailure).body)));
    },
    onSettled: () => void qc.invalidateQueries({ queryKey: ["order", id], exact: true }),
  });
  const pay = useMutation({
    mutationFn: () => goPay(api, id),
    onMutate: () => setPayMsg(null),
    onError: (e: ApiFailure) => {
      setPayMsg(t(e.body ? errorKey(e.body) : "common.offline"));
      void qc.invalidateQueries({ queryKey: ["order", id], exact: true });
    },
  });
  // Masked call: our number plus a PIN, so neither side sees the other's number.
  const call = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.notify.POST("/v1/notify/calls", { body: { order_id: id } });
      if (error) fail(error);
      return data;
    },
  });

  // Countdowns (unpaid order, free-cancel time), ticking once a second.
  const ticking = o.status === "awaiting_payment" || (isOpen(o.status) && !!o.cancel_until);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!ticking) return;
    const h = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(h);
  }, [ticking]);

  const pickup = o.fulfilment === "pickup";
  const brought = o.fulfilment === "restaurant"; // a party the restaurant brings itself
  const steps = stepsOf(o);
  const reached = steps.indexOf(o.status);
  const stepTime = (s: OrderStatus) => {
    const h = o.history?.find((x) => x.status === s)?.at;
    return h ? date(h, CLOCK) : "";
  };
  const left = timeLeft(o.payment_expires_at, now);
  const cancelLeft = o.cancel_until ? timeLeft(o.cancel_until, now) : null;
  const canCancel = isOpen(o.status) && o.can_cancel && (!o.cancel_until || cancelLeft);
  const refundable = o.payment_status === "paid" && o.payment_method === "online";
  const total = money(o.bill.total_paise);
  const refund = money(o.refund_paise || o.bill.total_paise);

  const restaurant = { lat: o.restaurant_lat, lng: o.restaurant_lng };
  const home = o.delivery_lat !== undefined && o.delivery_lng !== undefined ? { lat: o.delivery_lat, lng: o.delivery_lng } : null;
  const carrying = o.status === "picked_up";
  const target = carrying ? home : restaurant;
  const togo = at && target ? distanceM(at, target) : null;

  return (
    <div className="wrap page split">
      <div className="stack">
        <div>
          <p className="muted">
            {t("order.code", { code: o.code })}, <Link href={`/restaurant/${o.restaurant_id}`}>{o.restaurant_name}</Link>
          </p>
          <h1 aria-live="polite">{t(statusKey(o.status, o.fulfilment))}</h1>
          {!isOpen(o.status) ? null : o.scheduled_for && !o.party_id ? (
            <p className="strong">{slotText(t, locale, o.scheduled_for)}</p>
          ) : o.arrive_by && o.status !== "awaiting_payment" ? (
            <p className="strong">{t(pickup ? "how.readyBy" : "order.arriveBy", { time: date(o.arrive_by, CLOCK) })}</p>
          ) : null}
          {o.receiver ? <p>{t("gift.for", { name: o.receiver.name })}</p> : null}
        </div>
        {problem ? (
          <p className="notice bad-box" role="alert">
            {problem}
          </p>
        ) : null}

        {o.status === "awaiting_payment" ? (
          <div className="panel">
            {left ? <p>{t("order.payBy", { time: left })}</p> : null}
            {payMsg ? (
              <p className="bad" role="alert">
                {payMsg}
              </p>
            ) : null}
            <div className="row">
              <Button busy={pay.isPending} onClick={() => pay.mutate()}>
                {t("order.payNow", { amount: total })}
              </Button>
              {pickup || o.hide_bill ? null : (
                <Button kind="link" onClick={() => payCash.mutate()}>
                  {t("order.payCash")}
                </Button>
              )}
            </div>
          </div>
        ) : null}

        {o.status === "scheduled" ? (
          <div className="panel">
            <p>{t("when.changeHint")}</p>
            <div>
              <Button kind="plain" busy={move.isPending} onClick={() => setMoving(true)}>
                {t("when.change")}
              </Button>
            </div>
          </div>
        ) : null}

        {o.track_url && o.receiver && isOpen(o.status) && o.status !== "awaiting_payment" ? (
          <div className="panel">
            <p>{t("gift.shareHint", { name: o.receiver.name })}</p>
            <div className="row">
              <Button onClick={() => void share(t("gift.shareText", { name: o.receiver!.name, url: o.track_url! }))}>{t("gift.share")}</Button>
              <span role="status">{copied ? t("gift.copied") : ""}</span>
            </div>
          </div>
        ) : null}

        {o.delivery_otp && isOpen(o.status) && o.status !== "awaiting_payment" ? (
          <div className="otp">
            <span>{pickup ? t("how.code") : brought ? t("party.doorCode") : t("order.deliveryOtp", { otp: "" }).replace(/[:：]\s*$/, "")}</span>
            <b>{o.delivery_otp}</b>
          </div>
        ) : null}

        {pickup && isOpen(o.status) && o.status !== "awaiting_payment" ? (
          <div>
            <a className="btn plain" href={directionsUrl(o.restaurant_lat, o.restaurant_lng)} target="_blank" rel="noreferrer">
              {t("how.directions")}
            </a>
          </div>
        ) : null}

        {hasRider(o) ? (
          <>
            <TrackMap restaurant={restaurant} home={home} rider={at} label={t("web.map")} />
            <p className="strong" role="status">
              {!o.rider_id
                ? t("track.finding")
                : togo === null
                  ? t("track.assigned")
                  : carrying && rider?.other_stop_first
                    ? t("track.otherStop")
                    : carrying
                    ? t("web.arriving", { minutes: etaMinutes(togo), distance: distance(togo) })
                    : t("track.toRestaurant", { distance: distance(togo) })}
            </p>
          </>
        ) : null}

        {o.rider_id && isOpen(o.status) ? (
          <div className="panel">
            <h2>{t("order.riderContact")}</h2>
            <div className="row">
              <Link className="btn plain" href={`/chat/${o.id}`}>
                {t("order.chatRider")}
              </Link>
              <Button kind="plain" busy={call.isPending} onClick={() => call.mutate()}>
                {t("order.callRider")}
              </Button>
            </div>
            <p className={call.isError ? "bad" : "muted"} role="status">
              {call.isError ? t("order.callFailed") : call.data ? t("web.callPin", { number: call.data.number, pin: call.data.pin }) : t("order.numbersHidden")}
            </p>
          </div>
        ) : null}

        {reached >= 0 ? (
          <ol className="steps">
            {steps.map((s, i) => (
              <li key={s} className={i <= reached ? "done" : undefined}>
                <span>{t(stepKey(s, o.fulfilment))}</span>
                <span className="muted">{i <= reached ? stepTime(s) : ""}</span>
              </li>
            ))}
          </ol>
        ) : !isOpen(o.status) ? (
          <div className="stack">
            {o.fault === "restaurant" ? <p>{t("order.fault.restaurant")}</p> : null}
            {o.fault === "rider" || o.fault === "platform" ? <p>{t("order.fault.ours")}</p> : null}
            {reasonText(o.cancel_reason, t) ? <p className="muted">{reasonText(o.cancel_reason, t)}</p> : null}
            {o.fault === "customer" && o.payment_status === "paid" && !o.refund_paise ? <p>{t("order.noRefundLate")}</p> : null}
            {o.payment_status === "refunded" ? (
              <p className="notice good-box">
                {o.refund_to === "wallet" || o.payment_method === "wallet"
                  ? t("order.refundedWallet", { amount: refund })
                  : o.refund_to === "source"
                    ? t("order.refundedSource", { amount: refund })
                    : t("order.refunded")}
              </p>
            ) : null}
          </div>
        ) : null}

        <div className="row">
          {o.status === "delivered" ? (
            <Link className="btn" href={`/orders/${id}/rate`}>
              {t("rate.cta")}
            </Link>
          ) : null}
          {!isOpen(o.status) ? (
            <Button kind="plain" busy={again.busy} onClick={() => void again.reorder(o)}>
              {t("order.reorder")}
            </Button>
          ) : null}
          {canCancel ? (
            <Button kind="plain" busy={cancel.isPending} onClick={() => setAsking(true)}>
              {t("order.cancel")}
            </Button>
          ) : null}
          {o.status !== "awaiting_payment" && !((o.status === "placed" || o.status === "scheduled") && canCancel) ? (
            <Link className="link" href={`/orders/${id}/help`}>
              {t("order.getHelp")}
            </Link>
          ) : null}
        </div>
        {canCancel && cancelLeft ? <p className="muted">{t("order.freeCancel", { time: cancelLeft })}</p> : null}
        {!canCancel && (o.status === "accepted" || o.status === "ready") ? <p className="muted">{t("order.cantCancel")}</p> : null}
        {again.result ? (
          <div className="notice" role="alert">
            <p>
              {again.result.kind === "some" ? t("order.reorderMissing", { names: again.result.names }) : t(again.result.kind === "none" ? "order.reorderNone" : "common.offline")}
            </p>
            {again.result.kind === "some" ? <Link href="/cart">{t("cart.viewCart")}</Link> : null}
          </div>
        ) : null}
      </div>

      <aside className="panel">
        <h2>{t("order.items")}</h2>
        <ul className="stack" style={{ gap: 8 }}>
          {o.items.map((i, n) => (
            <li key={n} className="between" style={{ alignItems: "start" }}>
              <span>
                <VegMark veg={i.is_veg} /> {i.quantity} × {i.name}
                {i.options ? <span className="muted small"> {i.options.split(" · ").join(", ")}</span> : null}
                {i.for_name ? <span className="muted small"> {t("group.for", { name: i.for_name })}</span> : null}
              </span>
              <span>{money(i.unit_price_paise * i.quantity)}</span>
            </li>
          ))}
        </ul>
        <h2 style={{ marginTop: 8 }}>{t("order.bill")}</h2>
        <BillDetails bill={o.bill} pickup={pickup || brought} />
        {o.split ? (
          <>
            <h2 style={{ marginTop: 8 }}>{t("group.split")}</h2>
            {o.split.map((s, n) => (
              <div key={n} className="between">
                <span>{s.name}</span>
                <span>{money(s.share_paise)}</span>
              </div>
            ))}
            <p className="muted small">{t("group.splitHint")}</p>
          </>
        ) : null}
        <p className="muted">
          {o.payment_method === "cod" && o.payment_status === "pending" && isOpen(o.status)
            ? t("order.paidCash", { amount: total })
            : o.payment_status === "paid" && o.payment_method !== "cod"
              ? t(o.party_id ? "party.paid" : o.payment_method === "wallet" ? "order.paidWallet" : "order.paidOnline")
              : ""}
        </p>
        {o.delivery_address && !pickup ? (
          <>
            <h2 style={{ marginTop: 8 }}>{t("cart.address")}</h2>
            <p>{o.delivery_address}</p>
          </>
        ) : null}
      </aside>

      {moving ? (
        <SlotPicker
          restaurantId={o.restaurant_id}
          at={{ lat: o.delivery_lat ?? 0, lng: o.delivery_lng ?? 0 }}
          fulfilment={pickup ? "pickup" : "delivery"}
          value={o.scheduled_for}
          onPick={(s) => move.mutate(s)}
          onClose={() => setMoving(false)}
        />
      ) : null}
      {asking ? (
        <Dialog
          title={t("web.cancelTitle")}
          onClose={() => setAsking(false)}
          foot={
            <>
              <Button kind="plain" onClick={() => setAsking(false)}>
                {t("web.keepOrder")}
              </Button>
              {refundable ? null : (
                <Button
                  kind="danger"
                  onClick={() => {
                    setAsking(false);
                    cancel.mutate(undefined);
                  }}
                >
                  {t("order.cancel")}
                </Button>
              )}
            </>
          }
        >
          {refundable ? (
            <>
              <p>{t("order.refundWhere", { amount: total })}</p>
              {(["wallet", "source"] as const).map((to) => (
                <Button
                  key={to}
                  kind="plain"
                  onClick={() => {
                    setAsking(false);
                    cancel.mutate(to);
                  }}
                >
                  {t(to === "wallet" ? "order.refundToWallet" : "order.refundToSource")}
                </Button>
              ))}
            </>
          ) : null}
        </Dialog>
      ) : null}
    </div>
  );
}
