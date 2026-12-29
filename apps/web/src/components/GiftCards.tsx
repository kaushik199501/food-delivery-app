"use client";

import type { GiftCard } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { GIFT_AMOUNTS, GIFT_MAX, GIFT_MIN, giftAmount, giftText, spacedCode } from "@fd/customer-core/rewards";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { type FormEvent, useEffect, useState } from "react";

import { useMyName } from "@/lib/group";
import { useI18n } from "@/lib/i18n";
import { leave, newKey } from "@/lib/payments";
import { fail } from "@/lib/place";
import { mine, useSession } from "@/lib/session";
import { useShare } from "@/lib/share";

import { Account } from "./Account";
import { Button, Dialog, Field, RadioChip, Retry, Spinner } from "./ui";

const KEY = ["gift-cards"];

export function GiftCards() {
  const { t } = useI18n();
  return (
    <Account title={t("giftcard.title")}>
      <Cards />
    </Account>
  );
}

/** Buy a card, then send it and see whether it was used. */
function Cards() {
  const { t } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const [said, setSaid] = useState<{ good: boolean; text: string } | null>(null);
  const [cancelling, setCancelling] = useState<GiftCard | null>(null);
  const cards = useQuery({
    queryKey: KEY,
    meta: mine,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/gift-cards");
      if (!data) fail(error);
      return data.cards;
    },
  });

  // Back from the payment page: the address proves nothing, so ask our server.
  useEffect(() => {
    const id = new URLSearchParams(window.location.search).get("bought");
    if (!id) return;
    window.history.replaceState(null, "", window.location.pathname);
    void api.orders.POST("/v1/gift-cards/{id}/check", { params: { path: { id } } }).then(({ data }) => {
      if (!data) return;
      void qc.invalidateQueries({ queryKey: KEY });
      setSaid(data.status === "pending" ? { good: false, text: t("giftcard.notPaid") } : { good: true, text: t("giftcard.ready") });
    });
  }, [api, qc, t]);

  if (cards.isError && !cards.data) return <Retry onRetry={() => void cards.refetch()} />;
  if (!cards.data) return <Spinner />;
  return (
    <div className="stack-lg">
      {said ? (
        <p className={said.good ? "good strong" : "bad"} role="status">
          {said.text}
        </p>
      ) : null}
      {cards.data.length ? (
        <section className="stack">
          <h2>{t("giftcard.bought")}</h2>
          <div className="plans">
            {cards.data.map((c) => (
              <Card key={c.id} card={c} onCancel={() => setCancelling(c)} />
            ))}
          </div>
        </section>
      ) : null}
      <Buy />
      <p>
        {t("giftcard.have")} <Link href="/gift">{t("giftcard.see")}</Link>
      </p>
      {cancelling ? (
        <Cancel
          card={cancelling}
          onClose={() => setCancelling(null)}
          onDone={(c) => {
            qc.setQueryData<GiftCard[]>(KEY, (l) => l?.map((x) => (x.id === c.id ? c : x)));
            setCancelling(null);
            setSaid({ good: true, text: t("giftcard.cancelled") });
          }}
        />
      ) : null}
    </div>
  );
}

function Card({ card: c, onCancel }: { card: GiftCard; onCancel: () => void }) {
  const { t, locale, money, date } = useI18n();
  const { share, copied } = useShare();
  return (
    <article className="panel" style={{ alignContent: "start" }}>
      <div className="between">
        <strong style={{ font: "800 1.8rem/1 var(--display)" }}>{money(c.amount_paise)}</strong>
        <span className={c.status === "redeemed" ? "good strong" : "muted"}>{t(`giftcard.status.${c.status}`)}</span>
      </div>
      {c.to_name ? <p>{t("giftcard.forName", { name: c.to_name })}</p> : null}
      {c.code ? (
        <>
          <p className="code small-code">{spacedCode(c.code)}</p>
          {c.expires_at ? <p className="muted">{t("giftcard.until", { date: date(c.expires_at, { day: "numeric", month: "long", year: "numeric" }) })}</p> : null}
          <div className="row">
            <Button onClick={() => void share(giftText(t, locale, c))}>{t("giftcard.send")}</Button>
            {c.refund_until ? (
              <Button kind="link" onClick={onCancel}>
                {t("giftcard.cancel")}
              </Button>
            ) : null}
          </div>
          {copied ? <p role="status">{t("invite.copied")}</p> : null}
        </>
      ) : null}
    </article>
  );
}

function Buy() {
  const { t, money } = useI18n();
  const { api } = useSession();
  const name = useMyName();
  const [preset, setPreset] = useState<number | null>(GIFT_AMOUNTS[1] ?? null); // null: typed
  const [typed, setTyped] = useState("");
  const [to, setTo] = useState("");
  const [from, setFrom] = useState<string | null>(null);
  const [message, setMessage] = useState("");
  const [key, setKey] = useState(newKey); // one per card: pressing twice buys once
  const [busy, setBusy] = useState(false);
  const [tried, setTried] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const amount = preset ?? giftAmount(typed);
  const sender = from ?? name.data ?? "";

  async function buy(e: FormEvent) {
    e.preventDefault();
    setTried(true);
    if (!amount) return;
    setBusy(true);
    setError(null);
    try {
      const { data, error: err } = await api.orders.POST("/v1/gift-cards", {
        body: { amount_paise: amount, to_name: to, from_name: sender, message, idempotency_key: key, return_url: `${window.location.origin}/account/gift-cards` },
      });
      if (data?.checkout_url) {
        leave(data.checkout_url, `/account/gift-cards?bought=${data.card.id}`);
        return; // the page is on its way out
      }
      setError(t(errorKey(err)));
    } catch {
      setError(t("common.offline"));
    }
    setKey(newKey());
    setBusy(false);
  }

  return (
    <form className="stack" style={{ maxWidth: 560 }} onSubmit={(e) => void buy(e)}>
      <h2>{t("giftcard.buy")}</h2>
      <fieldset>
        <legend className="strong" style={{ marginBottom: 8 }}>
          {t("giftcard.amount")}
        </legend>
        <div className="chips">
          {GIFT_AMOUNTS.map((a) => (
            <RadioChip key={a} name="amount" checked={preset === a} onChange={() => setPreset(a)}>
              {money(a)}
            </RadioChip>
          ))}
          <RadioChip name="amount" checked={preset === null} onChange={() => setPreset(null)}>
            {t("giftcard.other")}
          </RadioChip>
        </div>
      </fieldset>
      {preset === null ? (
        <Field
          label={t("giftcard.other")}
          inputMode="numeric"
          autoFocus
          value={typed}
          hint={t("giftcard.range", { min: money(GIFT_MIN), max: money(GIFT_MAX) })}
          error={tried && !amount ? t("giftcard.range", { min: money(GIFT_MIN), max: money(GIFT_MAX) }) : null}
          onChange={(e) => setTyped(e.target.value)}
        />
      ) : null}
      <Field label={t("giftcard.to")} value={to} maxLength={60} autoComplete="off" onChange={(e) => setTo(e.target.value)} />
      <Field label={t("giftcard.from")} value={sender} maxLength={60} autoComplete="name" onChange={(e) => setFrom(e.target.value)} />
      <Field area label={t("giftcard.message")} value={message} maxLength={200} placeholder={t("giftcard.messageHint")} onChange={(e) => setMessage(e.target.value)} />
      {error ? (
        <p className="bad" role="alert">
          {error}
        </p>
      ) : null}
      <div>
        <Button type="submit" busy={busy}>{amount ? t("giftcard.pay", { amount: money(amount) }) : t("giftcard.buy")}</Button>
      </div>
      <p className="muted">{t("giftcard.rules")}</p>
    </form>
  );
}

/** Says what happens to the link and the money, then takes the card back. */
function Cancel({ card, onClose, onDone }: { card: GiftCard; onClose: () => void; onDone: (c: GiftCard) => void }) {
  const { t, money } = useI18n();
  const { api } = useSession();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function cancel() {
    setBusy(true);
    try {
      const { data, error: e } = await api.orders.POST("/v1/gift-cards/{id}/cancel", { params: { path: { id: card.id } } });
      if (data) return onDone(data);
      setError(t(errorKey(e)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }
  return (
    <Dialog title={t("giftcard.cancelTitle")} onClose={onClose}>
      <p>{t("giftcard.cancelBody", { amount: money(card.amount_paise) })}</p>
      {error ? (
        <p className="bad" role="alert">
          {error}
        </p>
      ) : null}
      <div className="row">
        <Button kind="danger" busy={busy} onClick={() => void cancel()}>
          {t("giftcard.cancel")}
        </Button>
        <Button kind="plain" onClick={onClose}>
          {t("giftcard.keep")}
        </Button>
      </div>
    </Dialog>
  );
}
