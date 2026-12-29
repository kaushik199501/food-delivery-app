"use client";

import type { PartyTerms, RestaurantPage } from "@fd/api-client";
import { labelOf } from "@fd/customer-core/addresses";
import { errorKey } from "@fd/customer-core/errors";
import {
  partyDays,
  partyDishes,
  partyNeeds,
  partyTimes,
  pickedLines,
  pickedPaise,
  type PartyPicks,
  PARTY_MAX_GUESTS,
  PARTY_MIN_GUESTS,
  wholeNumber,
} from "@fd/customer-core/party";
import { useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { type FormEvent, useId, useMemo, useState } from "react";

import { useI18n } from "@/lib/i18n";
import { usePartyTerms } from "@/lib/party";
import { newKey } from "@/lib/payments";
import { useAddresses, usePlace } from "@/lib/place";
import { useSession } from "@/lib/session";

import { AddressForm } from "./AddressForm";
import { NeedLogin } from "./NeedLogin";
import { Button, Dialog, Field, RadioChip, Retry, Spinner, VegMark } from "./ui";

/** On a menu: the way into a party order, when the restaurant takes them. */
export function PartyLink({ restaurantId }: { restaurantId: string }) {
  const { t } = useI18n();
  const terms = usePartyTerms(restaurantId).data;
  if (!terms?.enabled) return null;
  return (
    <div className="party-cta">
      <p>
        <strong>{t("party.cta")}</strong> <span className="muted">{t("party.ctaHint")}</span>
      </p>
      <Link href={`/restaurant/${restaurantId}/party`}>{t("party.open")}</Link>
    </div>
  );
}

/** Asking one restaurant for a price for many people. Nothing is paid here. */
export function PartyAsk({ page }: { page: RestaurantPage }) {
  const { t } = useI18n();
  const terms = usePartyTerms(page.restaurant.id);
  const title = t("party.askTitle", { name: page.restaurant.name });
  if (terms.isError) return <Retry onRetry={() => void terms.refetch()} />;
  if (!terms.data) return <Spinner />;
  if (!terms.data.enabled) {
    return (
      <div className="wrap page stack">
        <h1>{title}</h1>
        <p>{t("party.off")}</p>
        <Link href={`/restaurant/${page.restaurant.id}`}>{t("common.back")}</Link>
      </div>
    );
  }
  return (
    <NeedLogin title={title}>
      <Form page={page} terms={terms.data} title={title} />
    </NeedLogin>
  );
}

function Form({ page, terms, title }: { page: RestaurantPage; terms: PartyTerms; title: string }) {
  const { t, locale, money } = useI18n();
  const { api } = useSession();
  const router = useRouter();
  const qc = useQueryClient();
  const { place, setPicking, chooseAddress } = usePlace();
  const addresses = useAddresses();
  const saved = place.address;
  const dayId = useId();
  const timeId = useId();

  const days = useMemo(() => partyDays(locale, terms), [locale, terms]);
  const groups = useMemo(() => partyDishes(page.menu).filter((g) => g.dishes.length), [page.menu]);
  const [day, setDay] = useState(() => days[0]?.key ?? "");
  const [start, setStart] = useState("");
  const [guests, setGuests] = useState("");
  const [brings, setBrings] = useState(terms.delivers);
  const [picks, setPicks] = useState<PartyPicks>({});
  const [note, setNote] = useState("");
  const [adding, setAdding] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [key, setKey] = useState(newKey); // pressing twice asks once

  const times = partyTimes(locale, day, terms);
  const lines = pickedLines(groups, picks);
  const people = wholeNumber(guests, PARTY_MAX_GUESTS, PARTY_MIN_GUESTS);

  async function ask(e: FormEvent) {
    e.preventDefault();
    const missing = partyNeeds({ start: start || null, guests, brings, hasAddress: !!saved, lines: lines.length, note });
    if (missing) return setError(t(missing));
    setBusy(true);
    setError(null);
    try {
      const { data, error: err } = await api.orders.POST("/v1/parties", {
        body: {
          restaurant_id: page.restaurant.id,
          event_at: start,
          guests: people!,
          fulfilment: brings ? "restaurant" : "pickup",
          ...(brings && saved ? { address: { text: saved.text, lat: saved.lat, lng: saved.lng } } : {}),
          lines: lines.map((l) => ({ item_id: l.dish.itemId, ...(l.dish.variantId ? { variant_id: l.dish.variantId } : {}), quantity: l.quantity })),
          note,
          idempotency_key: key,
        },
      });
      if (data) {
        qc.setQueryData(["party", data.id], data);
        void qc.invalidateQueries({ queryKey: ["parties"] });
        router.push(`/account/parties/${data.id}`);
        return;
      }
      setError(t(errorKey(err)));
      setKey(newKey());
    } catch {
      setError(t("common.offline")); // the same key: the first try may have arrived
    }
    setBusy(false);
  }

  return (
    <form className="wrap page split" onSubmit={(e) => void ask(e)} onChange={() => setError(null)}>
      <div className="stack">
        <h1>{title}</h1>
        <section className="section">
          <h2>{t("party.when")}</h2>
          <div className="row" style={{ alignItems: "start" }}>
            <label className="field grow" htmlFor={dayId}>
              <span>{t("party.day")}</span>
              <select
                id={dayId}
                className="input"
                value={day}
                onChange={(e) => {
                  setDay(e.target.value);
                  setStart("");
                }}
              >
                {days.map((d) => (
                  <option key={d.key} value={d.key}>
                    {d.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="field grow" htmlFor={timeId}>
              <span>{t("party.time")}</span>
              <select id={timeId} className="input" value={start} onChange={(e) => setStart(e.target.value)}>
                <option value="">{t("party.pickTime")}</option>
                {times.map((x) => (
                  <option key={x.start} value={x.start}>
                    {x.label}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <p className="muted">{t("party.noticeHours", { hours: terms.min_notice_hours })}</p>
          <Field label={t("party.guests")} inputMode="numeric" value={guests} hint={t("party.guestsRange")} onChange={(e) => setGuests(e.target.value)} />
        </section>

        <section className="section">
          <h2>{t("party.how")}</h2>
          {terms.delivers ? (
            <div className="chips">
              <RadioChip name="how" checked={brings} onChange={() => setBrings(true)}>
                {t("party.brings")}
              </RadioChip>
              <RadioChip name="how" checked={!brings} onChange={() => setBrings(false)}>
                {t("party.collect")}
              </RadioChip>
            </div>
          ) : (
            <p>
              {t("party.collectOnly")} {page.restaurant.address || page.restaurant.area}
            </p>
          )}
          {brings ? (
            <>
              <p className="muted">{t("party.bringsHint")}</p>
              {addresses.isLoading ? (
                <Spinner />
              ) : saved ? (
                <>
                  <p>
                    <strong>{labelOf(t, saved)}</strong>
                    <br />
                    {saved.text}
                  </p>
                  <div className="row">
                    <Button kind="link" onClick={() => setPicking(true)}>
                      {t("address.change")}
                    </Button>
                    <Button kind="link" onClick={() => setAdding(true)}>
                      {t("address.add")}
                    </Button>
                  </div>
                </>
              ) : (
                <div className="row">
                  <Button kind="plain" onClick={() => setAdding(true)}>
                    {t("address.add")}
                  </Button>
                  {addresses.data?.length ? (
                    <Button kind="link" onClick={() => setPicking(true)}>
                      {t("web.chooseSaved")}
                    </Button>
                  ) : null}
                </div>
              )}
            </>
          ) : null}
        </section>

        <section className="section">
          <h2>{t("party.dishes")}</h2>
          <p className="muted">{t("party.dishesHint")}</p>
          {groups.map((g, n) => (
            <details key={g.name} className="party-menu" open={n === 0}>
              <summary>
                {g.name}
                {g.dishes.some((d) => picks[d.key]) ? <span className="good"> ({g.dishes.filter((d) => picks[d.key]).length})</span> : null}
              </summary>
              {g.dishes.map((d) => (
                <div key={d.key} className="party-dish">
                  <VegMark veg={d.isVeg} />
                  <span>
                    {d.name}
                    {d.size ? `, ${d.size}` : ""}
                    <br />
                    <span className="muted">{money(d.pricePaise)}</span>
                  </span>
                  {people && !picks[d.key] ? (
                    <Button kind="link" className="nowrap" onClick={() => setPicks({ ...picks, [d.key]: String(people) })}>
                      {t("party.fill", { count: people })}
                    </Button>
                  ) : (
                    <span />
                  )}
                  <input
                    className="input"
                    inputMode="numeric"
                    maxLength={5}
                    aria-label={t("party.count", { name: d.size ? `${d.name}, ${d.size}` : d.name })}
                    value={picks[d.key] ?? ""}
                    placeholder="0"
                    onChange={(e) => setPicks({ ...picks, [d.key]: e.target.value.replace(/\D/g, "") })}
                  />
                </div>
              ))}
            </details>
          ))}
        </section>
        <section className="section" style={{ borderBottom: 0 }}>
          <Field area label={t("party.note")} placeholder={t("party.noteHint")} value={note} maxLength={1000} onChange={(e) => setNote(e.target.value)} />
        </section>
      </div>

      <aside className="sticky panel">
        {lines.length ? (
          <ul className="stack" style={{ gap: 6 }}>
            {lines.map((l) => (
              <li key={l.dish.key} className="between">
                <span>
                  {l.quantity} × {l.dish.name}
                  {l.dish.size ? `, ${l.dish.size}` : ""}
                </span>
                <span className="nowrap">{money(l.quantity * l.dish.pricePaise)}</span>
              </li>
            ))}
          </ul>
        ) : null}
        <div className="between strong">
          <span>{t("party.menuTotal")}</span>
          <span>{money(pickedPaise(lines))}</span>
        </div>
        {pickedPaise(lines) < terms.min_order_paise ? <p className="muted">{t("party.minimum", { amount: money(terms.min_order_paise) })}</p> : null}
        {error ? (
          <p className="bad" role="alert">
            {error}
          </p>
        ) : null}
        <Button type="submit" wide busy={busy}>
          {t("party.ask")}
        </Button>
        <p className="muted small">{t("party.askFree", { hours: terms.rules.reply_hours })}</p>
      </aside>
      {adding ? (
        <Dialog title={t("address.addTitle")} onClose={() => setAdding(false)}>
          <AddressForm
            saveLabel={t("address.saveAndUse")}
            onSaved={(a) => {
              chooseAddress(a);
              setAdding(false);
            }}
          />
        </Dialog>
      ) : null}
    </form>
  );
}
