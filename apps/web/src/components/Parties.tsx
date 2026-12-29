"use client";

import type { Party, PartyLine } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { isLiveParty, PARTY_MAX_GUESTS, PARTY_MIN_GUESTS, partyEnd, partyIsFree, partyWhen, wholeNumber } from "@fd/customer-core/party";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useEffect, useState } from "react";

import { useI18n } from "@/lib/i18n";
import { leave } from "@/lib/payments";
import { fail } from "@/lib/place";
import { mine, useSession } from "@/lib/session";

import { Account } from "./Account";
import { BillDetails } from "./BillDetails";
import { Button, Dialog, Field, RadioChip, Retry, Spinner, VegMark } from "./ui";

export function Parties() {
  const { t } = useI18n();
  return (
    <Account title={t("party.title")}>
      <List />
    </Account>
  );
}

function List() {
  const { t, locale } = useI18n();
  const { api } = useSession();
  const parties = useQuery({
    queryKey: ["parties"],
    meta: mine,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/parties");
      if (!data) fail(error);
      return data.parties;
    },
  });
  if (parties.isError && !parties.data) return <Retry onRetry={() => void parties.refetch()} />;
  if (!parties.data) return <Spinner />;
  if (!parties.data.length) return <p className="muted">{t("party.empty")}</p>;
  return (
    <ul className="rows">
      {parties.data.map((p) => (
        <li key={p.id}>
          <Link className="row-link" href={`/account/parties/${p.id}`}>
            <h3>{p.restaurant_name}</h3>
            <span>{t("party.people", { count: p.guests })}</span>
            <span className="muted">{partyWhen(locale, p.event_at)}</span>
            <span />
            <span className={isLiveParty(p) ? "good strong" : "muted"}>{t(`party.status.${p.status}`)}</span>
          </Link>
        </li>
      ))}
    </ul>
  );
}

export function PartyPage({ id }: { id: string }) {
  const { t } = useI18n();
  return (
    <Account title={t("party.title")}>
      <One id={id} />
    </Account>
  );
}

function One({ id }: { id: string }) {
  const { t, locale, money } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const [dialog, setDialog] = useState<"change" | "cancel" | null>(null);
  const [said, setSaid] = useState<{ good: boolean; text: string } | null>(null);
  const party = useQuery({
    queryKey: ["party", id],
    meta: mine,
    refetchInterval: (q) => (q.state.data && isLiveParty(q.state.data) ? 30_000 : false),
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/parties/{id}", { params: { path: { id } } });
      if (!data) fail(error);
      return data;
    },
  });
  const show = (p: Party) => {
    qc.setQueryData(["party", id], p);
    void qc.invalidateQueries({ queryKey: ["parties"] });
  };

  // Back from the payment page: the address proves nothing, so ask our server.
  useEffect(() => {
    if (!new URLSearchParams(window.location.search).has("paid")) return;
    window.history.replaceState(null, "", window.location.pathname);
    const before = Number(sessionStorage.getItem(`party-paid-${id}`) ?? 0);
    void api.orders.POST("/v1/parties/{id}/check", { params: { path: { id } } }).then(({ data }) => {
      if (!data) return;
      qc.setQueryData(["party", id], data);
      void qc.invalidateQueries({ queryKey: ["parties"] });
      setSaid(data.paid_paise > before ? { good: true, text: t("party.booked") } : { good: false, text: t("party.notPaid") });
    });
  }, [api, id, qc, t]);

  if (party.isError && !party.data) return <Retry onRetry={() => void party.refetch()} />;
  const p = party.data;
  if (!p) return <Spinner />;
  const end = partyEnd(p);
  return (
    <div className="stack-lg">
      <div className="stack" style={{ gap: 6 }}>
        <p className="muted">
          {t("order.code", { code: p.code })}, <Link href={`/restaurant/${p.restaurant_id}`}>{p.restaurant_name}</Link>
        </p>
        <h2 aria-live="polite">{t(`party.status.${p.status}`)}</h2>
        <p className="strong">
          {partyWhen(locale, p.event_at)}, {t("party.people", { count: p.guests })}
        </p>
        <p>{p.fulfilment === "restaurant" ? `${t("party.brings")}: ${p.address}` : t("party.collect")}</p>
        {p.status === "requested" ? <p>{t("party.replyBy", { time: partyWhen(locale, p.reply_by) })}</p> : null}
        {end ? <p>{t(end, { reason: p.close_reason ?? "" })}</p> : null}
        {p.refund_paise ? <p className="good strong">{t("party.refunded", { amount: money(p.refund_paise) })}</p> : null}
        {said ? (
          <p className={said.good ? "good strong" : "bad"} role="status">
            {said.text}
          </p>
        ) : null}
        {p.order_id ? (
          <div>
            <Link className="btn" href={`/orders/${p.order_id}`}>
              {t("party.track")}
            </Link>
          </div>
        ) : null}
        {!isLiveParty(p) && !p.order_id ? (
          <div>
            <Link className="btn plain" href={`/restaurant/${p.restaurant_id}/party`}>
              {t("party.again")}
            </Link>
          </div>
        ) : null}
      </div>

      {p.quote ? (
        <section className="panel" style={{ maxWidth: 560 }}>
          <h2>{t("party.theirPrice")}</h2>
          {p.quote.note ? <p>{p.quote.note}</p> : null}
          <Lines lines={p.quote.lines} />
          <BillDetails bill={p.quote.bill} pickup />
          {p.pay ? (
            <Pay
              key={`${p.status}-${p.quote.bill.total_paise}`}
              party={p}
              onPaid={(x) => {
                show(x);
                setSaid({ good: true, text: t("party.booked") });
              }}
              onChanged={() => void party.refetch()}
            />
          ) : null}
          {p.status === "quoted" ? (
            <div>
              <Button kind="link" onClick={() => setDialog("change")}>
                {t("party.change")}
              </Button>
            </div>
          ) : null}
        </section>
      ) : null}
      {!p.quote || p.status === "requested" ? (
        <section className="stack" style={{ maxWidth: 560 }}>
          <h2>{t("party.askedFor")}</h2>
          <Lines lines={p.lines} />
          {p.note ? <p style={{ whiteSpace: "pre-line" }}>{p.note}</p> : null}
        </section>
      ) : null}
      {p.can_cancel ? (
        <div>
          <Button kind="link" className="bad" onClick={() => setDialog("cancel")}>
            {t("party.cancel")}
          </Button>
        </div>
      ) : null}
      {dialog === "change" ? (
        <Change
          party={p}
          onClose={() => setDialog(null)}
          onDone={(x) => {
            show(x);
            setDialog(null);
          }}
        />
      ) : null}
      {dialog === "cancel" ? (
        <Cancel
          party={p}
          onClose={() => setDialog(null)}
          onDone={(x) => {
            show(x);
            setDialog(null);
          }}
        />
      ) : null}
    </div>
  );
}

function Lines({ lines }: { lines: PartyLine[] }) {
  const { money } = useI18n();
  return (
    <ul className="stack" style={{ gap: 6 }}>
      {lines.map((l, n) => (
        <li key={n} className="between">
          <span>
            <VegMark veg={l.is_veg} /> {l.quantity} × {l.name}
            {l.options ? <span className="muted"> ({l.options})</span> : null}
          </span>
          <span className="nowrap">{money(l.quantity * l.unit_price_paise)}</span>
        </li>
      ))}
    </ul>
  );
}

function Pay({ party: p, onPaid, onChanged }: { party: Party; onPaid: (p: Party) => void; onChanged: () => void }) {
  const { t, locale, money } = useI18n();
  const { api } = useSession();
  const [method, setMethod] = useState<"online" | "wallet">("online");
  const [busy, setBusy] = useState<"deposit" | "rest" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const wallet = useQuery({ queryKey: ["wallet"], meta: mine, queryFn: async () => (await api.orders.GET("/v1/wallet", {})).data ?? null });
  const balance = wallet.data?.balance_paise ?? 0;
  const { deposit_paise: deposit, rest_paise: rest } = p.pay!;
  const q = p.quote!;
  const least = deposit || rest;
  const by = method === "wallet" && balance < least ? "online" : method;

  async function pay(part: "deposit" | "rest") {
    setBusy(part);
    setError(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/parties/{id}/pay", {
        params: { path: { id: p.id } },
        body: { part, method: by, ...(by === "online" ? { return_url: `${window.location.origin}/account/parties/${p.id}` } : {}) },
      });
      if (data?.checkout_url) {
        sessionStorage.setItem(`party-paid-${p.id}`, String(p.paid_paise));
        return leave(data.checkout_url, `/account/parties/${p.id}?paid=1`);
      }
      if (data) return onPaid(data.party);
      setError(t(errorKey(e)));
      onChanged();
    } catch {
      setError(t("common.offline"));
    }
    setBusy(null);
  }
  const due = partyWhen(locale, q.balance_due_at);
  return (
    <div className="stack">
      {p.status === "quoted" ? (
        <>
          <p>{deposit ? t("party.depositRule", { time: due }) : t("party.allRule")}</p>
          <p>{partyIsFree(p) ? t("party.freeUntil", { time: partyWhen(locale, q.free_cancel_until) }) : t("party.notFree")}</p>
        </>
      ) : (
        <p className="notice">{t("party.restRule", { time: due, amount: money(q.deposit_paise) })}</p>
      )}
      {balance >= least ? (
        <fieldset>
          <legend className="strong" style={{ marginBottom: 8 }}>
            {t("party.payHow")}
          </legend>
          <div className="chips">
            <RadioChip name="method" checked={by === "online"} onChange={() => setMethod("online")}>
              {t("party.online")}
            </RadioChip>
            <RadioChip name="method" checked={by === "wallet"} onChange={() => setMethod("wallet")}>
              {t("party.wallet", { amount: money(balance) })}
            </RadioChip>
          </div>
        </fieldset>
      ) : null}
      {error ? (
        <p className="bad" role="alert">
          {error}
        </p>
      ) : null}
      {deposit ? (
        <Button wide busy={busy === "deposit"} disabled={!!busy} onClick={() => void pay("deposit")}>
          {t("party.payDeposit", { amount: money(deposit) })}
        </Button>
      ) : null}
      <Button wide kind={deposit ? "plain" : "main"} busy={busy === "rest"} disabled={!!busy || (by === "wallet" && balance < rest)} onClick={() => void pay("rest")}>
        {t(p.status === "quoted" ? "party.payAll" : "party.payRest", { amount: money(rest) })}
      </Button>
      {p.status === "quoted" ? <p className="muted small">{t("party.priceUntil", { time: partyWhen(locale, q.expires_at) })}</p> : null}
    </div>
  );
}

type Box = { party: Party; onClose: () => void; onDone: (p: Party) => void };

function Change({ party: p, onClose, onDone }: Box) {
  const { t } = useI18n();
  const { api } = useSession();
  const [note, setNote] = useState("");
  const [guests, setGuests] = useState(String(p.guests));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const people = wholeNumber(guests, PARTY_MAX_GUESTS, PARTY_MIN_GUESTS);
  async function send() {
    if (!people) return setError(t("party.need.guests"));
    setBusy(true);
    try {
      const { data, error: e } = await api.orders.POST("/v1/parties/{id}/change", { params: { path: { id: p.id } }, body: { note, guests: people } });
      if (data) return onDone(data);
      setError(t(errorKey(e)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }
  return (
    <Dialog
      title={t("party.change")}
      onClose={onClose}
      foot={
        <Button wide busy={busy} disabled={note.trim().length < 3} onClick={() => void send()}>
          {t("party.send")}
        </Button>
      }
    >
      <Field area label={t("party.changeHint")} value={note} maxLength={500} onChange={(e) => setNote(e.target.value)} />
      <Field label={t("party.guests")} inputMode="numeric" value={guests} onChange={(e) => setGuests(e.target.value)} />
      {error ? (
        <p className="bad" role="alert">
          {error}
        </p>
      ) : null}
    </Dialog>
  );
}

/** Says what comes back before anything is cancelled. */
function Cancel({ party: p, onClose, onDone }: Box) {
  const { t, money } = useI18n();
  const { api } = useSession();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const kept = p.paid_paise - p.cancel_refund_paise;
  async function cancel() {
    setBusy(true);
    try {
      const { data, error: e } = await api.orders.POST("/v1/parties/{id}/cancel", { params: { path: { id: p.id } }, body: {} });
      if (data) return onDone(data);
      setError(t(errorKey(e)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }
  return (
    <Dialog title={t("party.cancelTitle")} onClose={onClose}>
      {p.paid_paise ? null : <p>{t("party.cancelNothing")}</p>}
      {p.cancel_refund_paise ? <p>{t("party.cancelBack", { amount: money(p.cancel_refund_paise) })}</p> : null}
      {kept ? <p className="bad">{t("party.cancelKept", { amount: money(kept) })}</p> : null}
      {error ? (
        <p className="bad" role="alert">
          {error}
        </p>
      ) : null}
      <div className="row">
        <Button kind="danger" busy={busy} onClick={() => void cancel()}>
          {t("party.cancel")}
        </Button>
        <Button kind="plain" onClick={onClose}>
          {t("party.keep")}
        </Button>
      </div>
    </Dialog>
  );
}
