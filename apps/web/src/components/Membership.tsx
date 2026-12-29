"use client";

import type { MemberBenefits, Membership as Mine, MemberPeriod } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { benefitLines } from "@fd/customer-core/member";
import { type PayChoice, walletCovers } from "@fd/customer-core/payments";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useEffect, useState } from "react";

import { useCartView } from "@/lib/cart";
import { useI18n } from "@/lib/i18n";
import { leave, newKey } from "@/lib/payments";
import { fail } from "@/lib/place";
import { mine, useSession } from "@/lib/session";

import { Account } from "./Account";
import { Button, Dialog, Retry, Spinner } from "./ui";

export function Membership() {
  const { t } = useI18n();
  return (
    <Account title={t("member.title")}>
      <Plans />
    </Account>
  );
}

const KEY = ["membership"];

/** What you have, what it saved, and the plans to join or renew. */
function Plans() {
  const { t, money, date } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const hasCart = useCartView().items.length > 0;
  const [planId, setPlanId] = useState<string>();
  const [payment, setPayment] = useState<PayChoice>("online");
  const [busy, setBusy] = useState(false);
  const [key, setKey] = useState(newKey); // one per purchase: pressing twice buys once
  const [said, setSaid] = useState<{ good: boolean; text: string } | null>(null);
  const [cancelling, setCancelling] = useState<MemberPeriod | null>(null);

  const have = useQuery({
    queryKey: KEY,
    meta: mine,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/membership");
      if (!data) fail(error);
      return data;
    },
  });
  const plans = useQuery({
    queryKey: ["member-plans"],
    staleTime: 60_000,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/membership/plans");
      if (!data) fail(error);
      return data.plans;
    },
  });
  const wallet = useQuery({
    queryKey: ["wallet"],
    meta: mine,
    queryFn: async () => (await api.orders.GET("/v1/wallet", { params: { query: {} } })).data ?? null,
  });

  const changed = (m: Mine) => {
    qc.setQueryData(KEY, m);
    void qc.invalidateQueries({ queryKey: ["wallet"] });
    void qc.invalidateQueries({ queryKey: ["quote"] });
  };

  // Back from the payment page: the address proves nothing, so ask our server.
  useEffect(() => {
    const id = new URLSearchParams(window.location.search).get("joined");
    if (!id) return;
    window.history.replaceState(null, "", window.location.pathname);
    void api.orders.POST("/v1/membership/{id}/check", { params: { path: { id } } }).then(({ data }) => {
      if (!data) return;
      qc.setQueryData(KEY, data.membership);
      setSaid(data.status === "active" ? { good: true, text: t("member.welcome") } : { good: false, text: t("member.notPaid") });
    });
  }, [api, qc, t]);

  if (have.isError || plans.isError) return <Retry onRetry={() => (void have.refetch(), void plans.refetch())} />;
  if (!have.data || !plans.data) return <Spinner />;
  const { current, next } = have.data;
  const plan = plans.data.find((p) => p.id === planId) ?? plans.data[0];
  const day = (at: string) => date(at, { day: "numeric", month: "long", year: "numeric" });
  const canWallet = walletCovers(wallet.data?.balance_paise, plan?.price_paise);
  const method = payment === "wallet" && canWallet ? "wallet" : "online";

  async function buy() {
    if (!plan) return;
    setBusy(true);
    setSaid(null);
    try {
      const { data, error } = await api.orders.POST("/v1/membership", {
        body: {
          plan_id: plan.id,
          price_paise: plan.price_paise,
          method,
          idempotency_key: key,
          return_url: `${window.location.origin}/account/membership`,
        },
      });
      if (data?.checkout_url) {
        leave(data.checkout_url, `/account/membership?joined=${data.id}`);
        return; // the page is on its way out
      }
      if (data) {
        changed(data.membership);
        setSaid({ good: true, text: t("member.welcome") });
      } else {
        setSaid({ good: false, text: t(errorKey(error)) });
        void plans.refetch();
      }
      setKey(newKey());
    } catch {
      setSaid({ good: false, text: t("common.offline") });
    }
    setBusy(false);
  }

  return (
    <div className="stack-lg">
      {said ? (
        <p className={said.good ? "good strong" : "bad"} role="status">
          {said.text}
        </p>
      ) : null}
      {current ? (
        <section className="panel">
          <h2>{current.name}</h2>
          <p>{t("member.until", { date: day(current.ends_at) })}</p>
          <div>
            <p className="muted">{t("member.saved")}</p>
            <strong style={{ font: "800 2.4rem/1 var(--display)" }}>{money(current.saved_paise)}</strong>
            <p className="muted">{t("member.orders", { count: current.orders })}</p>
          </div>
          <Benefits of={current} />
          {next ? <p>{t("member.next", { from: day(next.starts_at), to: day(next.ends_at) })}</p> : null}
          {[current, next].map((p) =>
            p?.refund_until ? (
              <div key={p.id}>
                <Button kind="link" onClick={() => setCancelling(p)}>
                  {t(p === next ? "member.cancelNext" : "member.cancel", { amount: money(p.price_paise) })}
                </Button>
              </div>
            ) : null,
          )}
        </section>
      ) : null}

      {next || !plan ? null : (
        <section className="stack">
          <h2>{t(current ? "member.renewTitle" : "member.choose")}</h2>
          {current ? <p>{t("member.renewHint")}</p> : null}
          <fieldset className="plans">
            <legend className="sr">{t("member.choose")}</legend>
            {plans.data.map((p) => (
              <label key={p.id} className="panel plan">
                <span className="between">
                  <span className="row">
                    <input type="radio" name="plan" checked={p === plan} onChange={() => setPlanId(p.id)} />
                    <strong>{p.name}</strong>
                  </span>
                  <span>{t("member.price", { amount: money(p.price_paise), days: p.days })}</span>
                </span>
                <Benefits of={p} />
              </label>
            ))}
          </fieldset>
          {canWallet ? (
            <fieldset>
              <legend>{t("cart.payment")}</legend>
              <label className="option">
                <input type="radio" name="pay" checked={method === "online"} onChange={() => setPayment("online")} />
                {t("cart.online")}
              </label>
              <label className="option">
                <input type="radio" name="pay" checked={method === "wallet"} onChange={() => setPayment("wallet")} />
                {t("cart.wallet", { amount: money(wallet.data?.balance_paise ?? 0) })}
              </label>
            </fieldset>
          ) : null}
          <div>
            <Button busy={busy} onClick={() => void buy()}>
              {t(current ? "member.renew" : "member.join", { amount: money(plan.price_paise) })}
            </Button>
          </div>
          <p className="muted">
            {t("member.noAuto")} {plan.refund_days ? t("member.refund", { days: plan.refund_days }) : ""} {t("member.gst")}
          </p>
        </section>
      )}
      {!current && !plan ? <p className="muted">{t("member.none")}</p> : null}
      {hasCart ? (
        <p>
          <Link href="/cart">{t("member.backToCart")}</Link>
        </p>
      ) : null}
      {cancelling ? (
        <Cancel
          period={cancelling}
          isNext={cancelling === next}
          onClose={() => setCancelling(null)}
          onDone={(m) => {
            changed(m);
            setCancelling(null);
            setSaid({ good: true, text: t("member.cancelled") });
          }}
        />
      ) : null}
    </div>
  );
}

function Benefits({ of }: { of: MemberBenefits }) {
  const { t, locale } = useI18n();
  return (
    <ul className="benefits">
      {benefitLines(t, locale, of).map((l) => (
        <li key={l}>{l}</li>
      ))}
    </ul>
  );
}

/** Says what comes back and where, then cancels. */
function Cancel({ period: p, isNext, onClose, onDone }: { period: MemberPeriod; isNext: boolean; onClose: () => void; onDone: (m: Mine) => void }) {
  const { t, money } = useI18n();
  const { api } = useSession();
  const [to, setTo] = useState<"source" | "wallet">(p.method === "wallet" ? "wallet" : "source");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function cancel() {
    setBusy(true);
    try {
      const { data, error: e } = await api.orders.POST("/v1/membership/{id}/cancel", { params: { path: { id: p.id } }, body: { refund_to: to } });
      if (data) return onDone(data);
      setError(t(errorKey(e)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }
  return (
    <Dialog title={t("member.cancelTitle")} onClose={onClose}>
      <p>{t(isNext ? "member.cancelNextBody" : "member.cancelBody", { amount: money(p.price_paise) })}</p>
      {p.method === "online"
        ? (["source", "wallet"] as const).map((k) => (
            <label key={k} className="option">
              <input type="radio" name="refund" checked={to === k} onChange={() => setTo(k)} />
              {t(k === "wallet" ? "help.toWallet" : "help.toSource")}
            </label>
          ))
        : null}
      {error ? (
        <p className="bad" role="alert">
          {error}
        </p>
      ) : null}
      <div className="row">
        <Button kind="danger" busy={busy} onClick={() => void cancel()}>
          {t(isNext ? "member.cancelNext" : "member.cancel", { amount: money(p.price_paise) })}
        </Button>
        <Button kind="plain" onClick={onClose}>
          {t("member.keep")}
        </Button>
      </div>
    </Dialog>
  );
}
