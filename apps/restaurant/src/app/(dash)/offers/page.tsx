"use client";

import type { OfferLimits, OwnOffer } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent, type ReactNode } from "react";

import { useI18n } from "@/lib/i18n";
import {
  addDays,
  badEnd,
  check,
  dayInKolkata,
  endOfDay,
  example,
  FIELD_OF,
  forGoal,
  offerStatus,
  toNewOffer,
  type Goal,
  type OfferField,
  type OfferForm,
  type OfferStatus,
  type Problems,
} from "@/lib/offers";
import { useRestaurant } from "@/lib/restaurant";
import { useSession } from "@/lib/session";

const GOALS: Goal[] = ["new", "big", "more"];
const TONE: Record<OfferStatus, string> = { live: "pill pill-ok", scheduled: "pill", paused: "pill pill-warn", ended: "pill", used_up: "pill pill-warn", stopped: "pill pill-bad" };

function useOffers(id: string) {
  const { api } = useSession();
  return useQuery({
    queryKey: ["offers", id],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/restaurants/{restaurantID}/offers", { params: { path: { restaurantID: id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
  });
}

/** The outlet's own offers (#45): make one, see what it brought in, pause it. Owners only. */
export default function OffersPage() {
  const { t } = useI18n();
  const { id } = useRestaurant();
  const q = useOffers(id);
  const [form, setForm] = useState(false);
  const [now] = useState(() => new Date());
  const l = q.data?.limits;
  const offers = q.data?.offers ?? [];
  const running = offers.filter((o) => o.self_serve && ["live", "scheduled", "used_up"].includes(offerStatus(o, now))).length;
  const full = !!l && running >= l.max_live;

  return (
    <main className="page">
      <h1 style={{ marginTop: 0 }}>{t("rest.tab.offers")}</h1>
      <p className="muted">{t("rest.offer.hint")}</p>
      {q.isPending && <p className="muted">{t("common.wait")}</p>}
      {q.isError && <p className="error">{t("common.error")}</p>}
      {l && !l.enabled && <p className="note">{t("rest.offer.off")}</p>}
      {l?.enabled && full && <p className="note">{t("rest.offer.full", { count: l.max_live })}</p>}
      {l?.enabled && !full && !form && (
        <button className="btn btn-primary" style={{ marginBottom: 16 }} onClick={() => setForm(true)}>
          {t("rest.offer.new")}
        </button>
      )}
      {l && form && <NewOfferForm key={id} id={id} limits={l} onDone={() => setForm(false)} />}
      {q.data && offers.length === 0 && !form && <div className="empty">{t("rest.offer.none")}</div>}
      {l && offers.map((o) => <OfferCard key={o.id} o={o} restaurantId={id} limits={l} now={now} />)}
      {offers.length > 0 && <p className="muted hint">{t("rest.offer.r.note")}</p>}
    </main>
  );
}

function NewOfferForm({ id, limits, onDone }: { id: string; limits: OfferLimits; onDone: () => void }) {
  const { api } = useSession();
  const { t, money } = useI18n();
  const qc = useQueryClient();
  const [now] = useState(() => new Date());
  const [goal, setGoal] = useState<Goal>("new");
  const [f, setF] = useState<OfferForm>(() => forGoal("new", limits, now));
  const [problems, setProblems] = useState<Problems>({});

  const set = (patch: Partial<OfferForm>, ...fields: OfferField[]) => {
    setF((old) => ({ ...old, ...patch }));
    setProblems((p) => Object.fromEntries(Object.entries(p).filter(([k]) => !fields.includes(k as OfferField))));
    if (!save.isPending) save.reset();
  };
  const what =
    f.kind === "percent"
      ? t("offer.percentUpTo", { percent: f.amount || "0", max: money(Number(f.cap || 0) * 100) })
      : t("offer.flat", { amount: money(Number(f.amount || 0) * 100) });
  const title = f.title ?? what;
  const ex = example(f);

  const save = useMutation({
    mutationFn: async () => {
      const { error } = await api.orders.POST("/v1/restaurants/{restaurantID}/offers", {
        params: { path: { restaurantID: id } },
        body: toNewOffer(f, title, now),
      });
      if (!error) return;
      const fields = error.error.fields;
      if (fields) {
        // The server knows the limits as they are now, and which codes are taken.
        const mine = check(f, title, limits, now);
        const found: Problems = {};
        for (const k of Object.keys(fields)) {
          const field = FIELD_OF[k];
          if (field) found[field] = mine[field] ?? { key: field === "code" ? "rest.offer.err.codeTaken" : field === "title" ? "rest.offer.err.title" : "common.error" };
        }
        setProblems(found);
        throw new Error("fields");
      }
      throw new Error(error.error.code);
    },
    onSuccess: onDone,
    onSettled: () => qc.invalidateQueries({ queryKey: ["offers", id] }),
  });

  function submit(e: FormEvent) {
    e.preventDefault();
    const p = check(f, title, limits, now);
    setProblems(p);
    if (Object.keys(p).length === 0) save.mutate();
  }

  const field = (name: OfferField, label: MessageKey, input: ReactNode, hint?: MessageKey) => {
    const p = problems[name];
    return (
      <div className="field">
        <label htmlFor={`of-${name}`}>{t(label)}</label>
        {input}
        {p ? (
          <span className="error hint" role="alert" style={{ margin: 0 }}>
            {t(p.key, p.vars)}
          </span>
        ) : (
          hint && <span className="muted hint">{t(hint)}</span>
        )}
      </div>
    );
  };
  const number = (name: "amount" | "cap" | "min" | "each" | "total") => (
    <input id={`of-${name}`} inputMode="numeric" value={f[name]} aria-invalid={!!problems[name]} onChange={(e) => set({ [name]: e.target.value }, name)} />
  );
  const today = dayInKolkata(now);

  return (
    <form className="card" noValidate onSubmit={submit}>
      <h2 style={{ marginTop: 0, fontSize: 18 }}>{t("rest.offer.goal")}</h2>
      <div className="chips" role="group" aria-label={t("rest.offer.goal")} style={{ marginBottom: 16 }}>
        {GOALS.map((g) => (
          <button
            key={g}
            type="button"
            className="btn btn-small btn-chip"
            aria-pressed={goal === g}
            onClick={() => {
              setGoal(g);
              setF(forGoal(g, limits, now));
              setProblems({});
            }}
          >
            {t(`rest.offer.goal.${g}` as MessageKey)}
          </button>
        ))}
      </div>
      <div className="offer-grid">
        <div className="field">
          <label htmlFor="of-kind">{t("rest.offer.kind")}</label>
          <select id="of-kind" value={f.kind} onChange={(e) => set({ kind: e.target.value as OfferForm["kind"], cap: f.cap || "80" }, "amount", "cap", "min")}>
            <option value="percent">{t("rest.offer.kind.percent")}</option>
            <option value="flat">{t("rest.offer.kind.flat")}</option>
          </select>
        </div>
        {field("amount", f.kind === "percent" ? "rest.offer.percent" : "rest.offer.amount", number("amount"))}
        {f.kind === "percent" && field("cap", "rest.offer.cap", number("cap"))}
        {field("min", "rest.offer.min", number("min"))}
      </div>
      {ex && <p className="offer-example">{t("rest.offer.example", { order: money(ex.order), saving: money(ex.saving) })}</p>}
      <div className="offer-grid">
        <div className="field">
          <label htmlFor="of-who">{t("rest.offer.who")}</label>
          <select id="of-who" value={f.newOnly ? "new" : "all"} onChange={(e) => set({ newOnly: e.target.value === "new" }, "each")}>
            <option value="all">{t("rest.offer.who.all")}</option>
            <option value="new">{t("rest.offer.who.new")}</option>
          </select>
        </div>
        {!f.newOnly && field("each", "rest.offer.each", number("each"))}
        {field("total", "rest.offer.total", number("total"))}
        <div className="field">
          <label htmlFor="of-starts">{t("rest.offer.starts")}</label>
          <input id="of-starts" type="date" min={today} value={f.starts} onChange={(e) => set({ starts: e.target.value }, "ends")} />
        </div>
        {field("ends", "rest.offer.ends", <input id="of-ends" type="date" min={f.starts} value={f.ends} onChange={(e) => set({ ends: e.target.value }, "ends")} />)}
        {field(
          "code",
          "rest.offer.code",
          <input id="of-code" maxLength={20} autoComplete="off" value={f.code} onChange={(e) => set({ code: e.target.value.replace(/[^a-z0-9]/gi, "").toUpperCase() }, "code")} />,
        )}
      </div>
      {field(
        "title",
        "rest.offer.titleField",
        <input id="of-title" maxLength={60} value={title} onChange={(e) => set({ title: e.target.value }, "title")} />,
        "rest.offer.titleHint",
      )}
      {save.isError && save.error.message !== "fields" && (
        <p className="error" role="alert">
          {save.error.message === "too_many_offers" ? t("rest.offer.full", { count: limits.max_live }) : t(save.error.message === "offers_off" ? "rest.offer.off" : "common.error")}
        </p>
      )}
      <div className="actions">
        <button className="btn btn-primary" disabled={save.isPending}>
          {save.isPending ? t("common.wait") : t("rest.offer.start")}
        </button>
        <button type="button" className="btn" onClick={onDone}>
          {t("rest.offer.cancel")}
        </button>
      </div>
    </form>
  );
}

function OfferCard({ o, restaurantId, limits, now }: { o: OwnOffer; restaurantId: string; limits: OfferLimits; now: Date }) {
  const { api } = useSession();
  const { t, money, locale } = useI18n();
  const qc = useQueryClient();
  const key = ["offers", restaurantId];
  const [ends, setEnds] = useState<string | null>(null);
  const date = (iso: string) => new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "short", timeZone: "Asia/Kolkata" }).format(new Date(iso));

  const change = useMutation({
    mutationFn: async (v: { is_active: boolean; ends_at: string }) => {
      const { error } = await api.orders.PUT("/v1/restaurants/{restaurantID}/offers/{offerID}", {
        params: { path: { restaurantID: restaurantId, offerID: o.id } },
        body: { ...v, total_limit: o.total_limit },
      });
      if (error) throw new Error(error.error.code);
    },
    onMutate: async (v) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<{ limits: OfferLimits; offers: OwnOffer[] }>(key);
      qc.setQueryData<typeof before>(key, (old) => old && { ...old, offers: old.offers.map((x) => (x.id === o.id ? { ...x, ...v } : x)) });
      return { before };
    },
    onSuccess: () => setEnds(null),
    onError: (_e, _v, c) => qc.setQueryData(key, c?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });

  const status = offerStatus(o, now);
  const mine = o.self_serve && status !== "stopped";
  const day = o.ends_at ? dayInKolkata(new Date(o.ends_at)) : "";
  const starts = o.starts_at ? dayInKolkata(new Date(o.starts_at)) : "";
  const today = dayInKolkata(now);
  const wrongEnd = ends !== null && badEnd(starts, ends, limits, now);
  const problem = change.error?.message;

  return (
    <section className="card">
      <div className="card-head">
        <strong style={{ fontSize: 17 }}>{o.title}</strong>
        <span className={TONE[status]}>{t(`rest.offer.status.${status}` as MessageKey, { date: o.starts_at ? date(o.starts_at) : "" })}</span>
      </div>
      <div className="meta">
        <span className="offer-code">{o.code}</span>
        {o.min_order_paise > 0 && <span>{t("offer.minOrder", { amount: money(o.min_order_paise) })}</span>}
        {o.new_here_only && <span>{t("rest.offer.who.new")}</span>}
        {o.ends_at && status !== "ended" && <span>{t("rest.offer.until", { date: date(o.ends_at) })}</span>}
        {!o.self_serve && <span>{t("rest.offer.byUs")}</span>}
      </div>
      <div className="offer-results">
        <Result label={t("rest.offer.r.orders")} value={String(o.delivered)} />
        <Result label={t("rest.offer.r.sales")} value={money(o.sales_paise)} />
        <Result label={t("rest.offer.r.cost")} value={money(o.discount_given_paise)} />
        <Result label={t("rest.offer.r.new")} value={String(o.new_customers)} />
      </div>
      {problem && (
        <p className="error" role="alert">
          {problem === "too_many_offers" ? t("rest.offer.full", { count: limits.max_live }) : t(problem === "offers_off" ? "rest.offer.off" : "common.error")}
        </p>
      )}
      {mine && ends === null && (
        <div className="actions">
          {status === "ended" ? null : (
            <button className="btn btn-small" disabled={change.isPending} onClick={() => change.mutate({ is_active: !o.is_active, ends_at: o.ends_at! })}>
              {t(o.is_active ? "rest.offer.pause" : "rest.offer.resume")}
            </button>
          )}
          <button className="btn btn-small" onClick={() => setEnds(day < today ? addDays(today, 6) : day)}>
            {t("rest.offer.extend")}
          </button>
        </div>
      )}
      {ends !== null && (
        <form
          className="row"
          onSubmit={(e) => {
            e.preventDefault();
            if (!wrongEnd) change.mutate({ is_active: true, ends_at: endOfDay(ends) });
          }}
        >
          <label htmlFor={`end-${o.id}`}>{t("rest.offer.ends")}</label>
          <input id={`end-${o.id}`} type="date" min={today} value={ends} onChange={(e) => setEnds(e.target.value)} />
          <button className="btn btn-small btn-primary" disabled={wrongEnd || change.isPending}>
            {t("rest.offer.save")}
          </button>
          <button type="button" className="btn btn-small" onClick={() => setEnds(null)}>
            {t("rest.offer.cancel")}
          </button>
          {wrongEnd && <span className="error hint">{t("rest.offer.err.ends", { days: limits.max_days })}</span>}
        </form>
      )}
    </section>
  );
}

function Result({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <span className="muted hint">{label}</span>
      <strong>{value}</strong>
    </div>
  );
}
