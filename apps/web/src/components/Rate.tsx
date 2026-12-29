"use client";

import type { Order, RatingState } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { isOn } from "@fd/customer-core/flags";
import { keepFitting, STAR_WORDS, tagKey, tagsFor, tipPaise, toggle } from "@fd/customer-core/rating";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useEffect, useId, useState } from "react";

import { useFlags } from "@/lib/flags";
import { useI18n } from "@/lib/i18n";
import { useOrder, useWallet } from "@/lib/orders";
import { goTip } from "@/lib/payments";
import { type ApiFailure, fail } from "@/lib/place";
import { mine, useSession } from "@/lib/session";

import { NeedLogin } from "./NeedLogin";
import { Button, Field, RadioChip, Retry, Spinner } from "./ui";

export function Rate({ id }: { id: string }) {
  return (
    <NeedLogin>
      <Page id={id} />
    </NeedLogin>
  );
}

/** Stars for the food and the delivery, quick tags, a review, and a tip for the rider. */
function Page({ id }: { id: string }) {
  const { t } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const order = useOrder(id);
  const state = useQuery({
    queryKey: ["order", id, "rating"],
    meta: mine,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}/rating", { params: { path: { id } } });
      if (error) fail(error);
      return data;
    },
  });
  const [editing, setEditing] = useState(false);

  // Back from paying a tip: our server says how it went.
  useEffect(() => {
    if (!new URLSearchParams(window.location.search).has("tip")) return;
    window.history.replaceState(null, "", window.location.pathname);
    void api.orders
      .POST("/v1/orders/{id}/tip-check", { params: { path: { id } } })
      .catch(() => undefined)
      .then(() => qc.invalidateQueries({ queryKey: ["order", id, "rating"] }));
  }, [api, id, qc]);

  const s = state.data;
  const o = order.data;
  if ((state.isError && !s) || (order.isError && !o)) return <Retry onRetry={() => void Promise.all([state.refetch(), order.refetch()])} />;
  if (!s || !o) return <Spinner />;
  const saved = s.rating;
  return (
    <div className="wrap narrow page stack-lg">
      <div>
        <Link href={`/orders/${id}`}>{t("order.code", { code: o.code })}</Link>
        <h1>{t("rate.title", { name: o.restaurant_name })}</h1>
      </div>
      {s.can_rate && (!saved || editing) ? (
        <RateForm id={id} s={s} onDone={() => setEditing(false)} />
      ) : saved ? (
        <div className="panel">
          <h2>{t("rate.thanks")}</h2>
          <p className="facts">
            <span>
              {t("rate.yourFood")} {saved.food_stars} ★
            </span>
            {saved.delivery_stars ? (
              <span>
                {t("rate.yourDelivery")} {saved.delivery_stars} ★
              </span>
            ) : null}
          </p>
          {saved.review ? <p>“{saved.review}”</p> : null}
          {saved.review_status === "pending" ? <p className="muted">{t("rate.pending")}</p> : null}
          {saved.review_status === "hidden" ? <p className="muted">{t("rate.hidden")}</p> : null}
          {saved.reply ? (
            <div>
              <strong>{t("rate.replyFrom", { name: o.restaurant_name })}</strong>
              <p>{saved.reply}</p>
            </div>
          ) : null}
          {s.can_rate ? (
            <div>
              <Button kind="link" onClick={() => setEditing(true)}>
                {t("rate.change")}
              </Button>
            </div>
          ) : null}
        </div>
      ) : (
        <p className="muted">{t("rate.closed")}</p>
      )}
      <Tip s={s} o={o} />
    </div>
  );
}

function RateForm({ id, s, onDone }: { id: string; s: RatingState; onDone: () => void }) {
  const { t } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const old = s.rating;
  const [food, setFood] = useState(old?.food_stars ?? 0);
  const [ride, setRide] = useState(old?.delivery_stars ?? 0);
  const [foodTags, setFoodTags] = useState(old?.food_tags ?? []);
  const [rideTags, setRideTags] = useState(old?.delivery_tags ?? []);
  const [review, setReview] = useState(old?.review ?? "");
  const foodFits = tagsFor("food", food, s.food_tags);
  const rideFits = tagsFor("delivery", ride, s.delivery_tags);
  const save = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.orders.PUT("/v1/orders/{id}/rating", {
        params: { path: { id } },
        body: { food_stars: food, ...(s.has_rider && ride ? { delivery_stars: ride } : {}), food_tags: keepFitting(foodTags, foodFits), delivery_tags: keepFitting(rideTags, rideFits), review: review.trim() },
      });
      if (error) fail(error);
      return data;
    },
    onSuccess: (r) => {
      qc.setQueryData<RatingState>(["order", id, "rating"], (v) => (v ? { ...v, rating: r } : v));
      onDone();
    },
  });
  return (
    <form
      className="stack"
      onSubmit={(e) => {
        e.preventDefault();
        if (food) save.mutate();
      }}
    >
      <Stars label={t("rate.food")} value={food} onChange={setFood} />
      <Tags tags={foodFits} picked={foodTags} onToggle={(x) => setFoodTags((p) => toggle(p, x))} />
      {s.has_rider ? (
        <>
          <Stars label={t("rate.delivery")} value={ride} onChange={setRide} />
          <Tags tags={rideFits} picked={rideTags} onToggle={(x) => setRideTags((p) => toggle(p, x))} />
        </>
      ) : null}
      {food ? <Field area label={t("rate.reviewTitle")} hint={t("rate.reviewHint")} placeholder={t("rate.reviewPlaceholder")} maxLength={1000} value={review} onChange={(e) => setReview(e.target.value)} /> : null}
      {save.isError ? (
        <p className="bad" role="alert">
          {t(errorKey((save.error as ApiFailure).body))}
        </p>
      ) : null}
      <div>
        <Button type="submit" disabled={!food} busy={save.isPending}>
          {t(old ? "rate.update" : "rate.submit")}
        </Button>
      </div>
    </form>
  );
}

function Stars({ label, value, onChange }: { label: string; value: number; onChange: (n: number) => void }) {
  const { t } = useI18n();
  const name = useId();
  return (
    <fieldset>
      <legend>
        <h2>{label}</h2>
      </legend>
      <div className="row">
        <span className="stars">
          {STAR_WORDS.map((w, i) => (
            <label key={w} className={i < value ? "on" : undefined}>
              <input type="radio" name={name} checked={value === i + 1} onChange={() => onChange(i + 1)} />
              <span className="sr">{`${i + 1}: ${t(w)}`}</span>
              <span aria-hidden="true">★</span>
            </label>
          ))}
        </span>
        <span className="muted" aria-hidden="true">
          {value ? t(STAR_WORDS[value - 1]!) : ""}
        </span>
      </div>
    </fieldset>
  );
}

function Tags({ tags, picked, onToggle }: { tags: string[]; picked: string[]; onToggle: (x: string) => void }) {
  const { t } = useI18n();
  if (!tags.length) return null;
  return (
    <div className="chips">
      {tags.map((x) => (
        <button key={x} type="button" className="chip" aria-pressed={picked.includes(x)} onClick={() => onToggle(x)}>
          {t(tagKey(x))}
        </button>
      ))}
    </div>
  );
}

function Tip({ s, o }: { s: RatingState; o: Order }) {
  const { t, money } = useI18n();
  const { api } = useSession();
  const qc = useQueryClient();
  const flags = useFlags(); // tips can be switched off without a release
  const wallet = useWallet(s.can_tip).data ?? 0;
  const [amount, setAmount] = useState<number | null>(s.tip_choices[1] ?? null);
  const [other, setOther] = useState("");
  const chosen = other ? tipPaise(other, s.tip_max_paise) : amount;
  const pay = useMutation({
    mutationFn: (method: "wallet" | "online") => goTip(api, o.id, chosen!, method),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["order", o.id, "rating"] });
      void qc.invalidateQueries({ queryKey: ["wallet"] });
    },
  });
  if (s.tip?.status === "paid") return <p className="notice good-box">{t("tip.thanks", { amount: money(s.tip.amount_paise) })}</p>;
  if (!s.can_tip || !isOn(flags.data, "tips", true)) return null;
  const label = chosen ? money(chosen) : "";
  const tooMuch = !!other && !chosen;
  return (
    <section className="panel">
      <h2>{t("tip.title")}</h2>
      <p>{s.checkout_tip_paise > 0 ? t("tip.alreadyAtCheckout", { amount: money(s.checkout_tip_paise) }) : t("tip.hint")}</p>
      <div className="chips">
        {s.tip_choices.map((p) => (
          <RadioChip
            key={p}
            name="tip"
            checked={!other && amount === p}
            onChange={() => {
              setOther("");
              setAmount(p);
            }}
          >
            {money(p)}
          </RadioChip>
        ))}
      </div>
      <Field label={t("tip.otherLabel", { max: money(s.tip_max_paise) })} inputMode="numeric" maxLength={4} value={other} aria-invalid={tooMuch || undefined} onChange={(e) => setOther(e.target.value.replace(/\D/g, ""))} />
      {pay.isError ? (
        <p className="bad" role="alert">
          {t(errorKey((pay.error as ApiFailure).body))}
        </p>
      ) : null}
      <div className="row">
        {chosen && wallet >= chosen ? (
          <Button busy={pay.isPending} onClick={() => pay.mutate("wallet")}>
            {t("tip.payWallet", { amount: label })}
          </Button>
        ) : null}
        <Button kind={chosen && wallet >= chosen ? "plain" : "main"} busy={pay.isPending} disabled={!chosen} onClick={() => pay.mutate("online")}>
          {t("tip.payOnline", { amount: label })}
        </Button>
      </div>
    </section>
  );
}
