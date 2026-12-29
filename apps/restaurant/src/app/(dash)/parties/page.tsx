"use client";

import type { Party, PartySettings, PartyTerms } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { partyEnd, partyWhen } from "@fd/customer-core/party";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";

import { useI18n } from "@/lib/i18n";
import { blankLine, groupParties, priceLines, quoteTotal, toPaise, toQuote } from "@/lib/party";
import { useRestaurant } from "@/lib/restaurant";
import { useSession } from "@/lib/session";

/** Party orders (#43): requests to price, booked days, and whether to take them at all. */
export default function PartiesPage() {
  const { api } = useSession();
  const { t } = useI18n();
  const restaurant = useRestaurant();
  const qc = useQueryClient();
  const key = ["parties", restaurant.id];
  const [past, setPast] = useState(false);

  const load = async (over: boolean): Promise<Party[]> => {
    const { data } = await api.orders.GET("/v1/parties/restaurants/{restaurantID}/list", { params: { path: { restaurantID: restaurant.id }, query: { past: over } } });
    if (!data) throw new Error("parties");
    return data.parties;
  };
  const open = useQuery({ queryKey: [...key, "open"], queryFn: () => load(false), refetchInterval: 60_000 });
  const old = useQuery({ queryKey: [...key, "past"], queryFn: () => load(true), enabled: past });
  const terms = useQuery({
    queryKey: ["party-terms", restaurant.id],
    queryFn: async (): Promise<PartyTerms> => {
      const { data } = await api.orders.GET("/v1/parties/restaurants/{restaurantID}", { params: { path: { restaurantID: restaurant.id } }, cache: "no-store" });
      if (!data) throw new Error("terms");
      return data;
    },
  });
  const refresh = () => void qc.invalidateQueries({ queryKey: key });
  const groups = groupParties(open.data ?? []);
  const sections = [
    ["party.r.toAnswer", groups.toAnswer],
    ["party.r.quoted", groups.quoted],
    ["party.r.booked", groups.booked],
  ] as const;

  return (
    <main className="page">
      <h1 style={{ marginTop: 0 }}>{t("party.title")}</h1>
      {open.isPending ? <p className="muted">{t("common.wait")}</p> : null}
      {open.isError && !open.data ? <p className="error">{t("common.error")}</p> : null}
      {open.data && !open.data.length ? <p className="empty">{t("party.r.none")}</p> : null}
      {sections.map(([title, list]) =>
        list.length ? (
          <section key={title} aria-label={t(title)}>
            <h2>
              {t(title)} <span className="count">{list.length}</span>
            </h2>
            {list.map((p) => (
              <PartyCard key={p.id} party={p} onDone={refresh} />
            ))}
          </section>
        ) : null,
      )}
      {terms.data && restaurant.isOwner ? <Settings key={restaurant.id} id={restaurant.id} terms={terms.data} /> : null}
      <h2 style={{ marginTop: 32 }}>
        <button className="btn" aria-expanded={past} onClick={() => setPast(!past)}>
          {t("party.r.past")}
        </button>
      </h2>
      {past && old.isPending ? <p className="muted">{t("common.wait")}</p> : null}
      {past ? old.data?.map((p) => <PartyCard key={p.id} party={p} onDone={refresh} />) : null}
      {past && old.data && !old.data.length ? <p className="empty">{t("party.r.none")}</p> : null}
    </main>
  );
}

function PartyCard({ party: p, onDone }: { party: Party; onDone: () => void }) {
  const { t, locale, money } = useI18n();
  const { isOwner } = useRestaurant();
  const [doing, setDoing] = useState<"price" | "decline" | "call-off" | null>(null);
  const when = (at: string) => partyWhen(locale, at);
  const lines = p.quote?.lines ?? p.lines;
  const end = partyEnd(p);
  const done = () => {
    setDoing(null);
    onDone();
  };
  return (
    <article className={`card${p.status === "requested" ? " new" : ""}`}>
      <div className="card-head">
        <strong style={{ fontSize: 18 }}>
          {when(p.event_at)}, {t("party.people", { count: p.guests })}
        </strong>
        <span className="muted" style={{ whiteSpace: "nowrap" }}>
          {p.code}
        </span>
      </div>
      <p style={{ margin: "0 0 8px" }}>
        {p.fulfilment === "restaurant" ? t("party.r.bringTo", { address: p.address ?? "", distance: ((p.distance_m ?? 0) / 1000).toFixed(1) }) : t("party.r.collects")}
      </p>
      <ul className="items">
        {lines.map((l, n) => (
          <li key={n}>
            <span className={l.is_veg ? "veg" : "veg non"} aria-label={l.is_veg ? t("restaurant.veg") : t("restaurant.nonVeg")} />
            <span className="qty">{l.quantity}×</span>
            <span>
              {l.name}
              {l.options ? <span className="line-options">{l.options}</span> : null}
            </span>
            <span style={{ marginLeft: "auto" }}>{money(l.quantity * l.unit_price_paise)}</span>
          </li>
        ))}
      </ul>
      {p.note ? (
        <p className="note" style={{ whiteSpace: "pre-line" }}>
          {p.note}
        </p>
      ) : null}
      <div className="meta">
        {p.status === "requested" ? <strong className="pill pill-warn">{t("party.r.answerBy", { time: when(p.reply_by) })}</strong> : null}
        {p.status === "quoted" && p.quote ? <span className="pill">{t("party.r.waitsUntil", { time: when(p.quote.expires_at) })}</span> : null}
        {p.quote && (p.status === "confirmed" || p.status === "paid") ? (
          <span className="pill pill-ok">{t("party.r.paidOf", { paid: money(p.paid_paise), total: money(p.quote.bill.total_paise) })}</span>
        ) : null}
        {["started", "declined", "cancelled", "expired"].includes(p.status) ? <span className="pill">{t(`party.status.${p.status}`)}</span> : null}
        {end ? <span>{t(end, { reason: p.close_reason ?? "" })}</span> : null}
      </div>
      {p.status === "confirmed" || p.status === "paid" ? <p className="muted">{t("party.r.onBoard")}</p> : null}
      {p.status === "cancelled" && p.paid_paise > (p.refund_paise ?? 0) ? <p>{t("party.r.depositKept", { amount: money(p.paid_paise - (p.refund_paise ?? 0)) })}</p> : null}

      {doing === "price" ? <PriceForm party={p} onDone={done} onCancel={() => setDoing(null)} /> : null}
      {doing === "decline" || doing === "call-off" ? <ReasonForm id={p.id} kind={doing} onDone={done} onCancel={() => setDoing(null)} /> : null}
      {doing ? null : p.status === "requested" || p.status === "quoted" ? (
        <div className="actions">
          <button className={p.status === "requested" ? "btn btn-primary" : "btn"} onClick={() => setDoing("price")}>
            {t(p.status === "requested" ? "party.r.price" : "party.r.newPrice")}
          </button>
          <button className="btn btn-danger" onClick={() => setDoing("decline")}>
            {t("party.r.decline")}
          </button>
        </div>
      ) : isOwner && (p.status === "confirmed" || p.status === "paid") ? (
        <button className="btn btn-danger" onClick={() => setDoing("call-off")}>
          {t("party.r.callOff")}
        </button>
      ) : null}
    </article>
  );
}

function PriceForm({ party: p, onDone, onCancel }: { party: Party; onDone: () => void; onCancel: () => void }) {
  const { api } = useSession();
  const { t, money } = useI18n();
  const [lines, setLines] = useState(() => priceLines(p));
  const [note, setNote] = useState(p.quote?.note ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [added, setAdded] = useState(0);
  const set = (key: string, patch: Partial<(typeof lines)[number]>) => setLines(lines.map((l) => (l.key === key ? { ...l, ...patch } : l)));

  async function send(e: FormEvent) {
    e.preventDefault();
    const quote = toQuote(lines);
    if (!quote) return setError(t("party.r.checkLines"));
    setBusy(true);
    setError(null);
    try {
      const { data, error: err } = await api.orders.POST("/v1/parties/{id}/quote", { params: { path: { id: p.id } }, body: { lines: quote, note } });
      if (data) return onDone();
      setError(t(errorKey(err)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }
  return (
    <form onSubmit={(e) => void send(e)} onChange={() => setError(null)}>
      <div className="party-lines" role="group" aria-label={t("party.r.price")}>
        <div className="party-line party-head" aria-hidden="true">
          <span>{t("party.r.item")}</span>
          <span>{t("party.r.qty")}</span>
          <span>{t("party.r.each")}</span>
        </div>
        {lines.map((l) => (
          <div key={l.key} className="party-line">
            <div>
              <input aria-label={t("party.r.item")} maxLength={120} value={l.name} onChange={(e) => set(l.key, { name: e.target.value })} />
              {l.options ? <span className="line-options">{l.options}</span> : null}
              {l.itemId ? null : (
                <label className="check small">
                  <input type="checkbox" checked={l.isVeg} onChange={(e) => set(l.key, { isVeg: e.target.checked })} />
                  {t("party.r.veg")}
                </label>
              )}
            </div>
            <input aria-label={t("party.r.qty")} inputMode="numeric" maxLength={4} value={l.quantity} onChange={(e) => set(l.key, { quantity: e.target.value.trim() })} />
            <input aria-label={t("party.r.each")} inputMode="decimal" maxLength={10} value={l.price} onChange={(e) => set(l.key, { price: e.target.value })} />
            <button
              type="button"
              className="btn btn-small"
              aria-label={t("party.r.removeLine", { name: l.name })}
              disabled={lines.length === 1}
              onClick={() => setLines(lines.filter((x) => x.key !== l.key))}
            >
              ✕
            </button>
          </div>
        ))}
      </div>
      <button
        type="button"
        className="btn btn-small"
        onClick={() => {
          setLines([...lines, blankLine(added)]);
          setAdded(added + 1);
        }}
      >
        + {t("party.r.addLine")}
      </button>
      <p>
        <strong>
          {t("party.r.total")}: {money(quoteTotal(lines))}
        </strong>
        <br />
        <span className="muted">{t("party.r.taxHint")}</span>
      </p>
      <div className="field">
        <label htmlFor={`note-${p.id}`}>{t("party.r.note")}</label>
        <textarea id={`note-${p.id}`} rows={2} maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} />
      </div>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
      <div className="actions">
        <button className="btn btn-primary" disabled={busy}>
          {t("party.r.price")}
        </button>
        <button type="button" className="btn" onClick={onCancel}>
          {t("common.cancel")}
        </button>
      </div>
    </form>
  );
}

function ReasonForm({ id, kind, onDone, onCancel }: { id: string; kind: "decline" | "call-off"; onDone: () => void; onCancel: () => void }) {
  const { api } = useSession();
  const { t } = useI18n();
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function send(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      const args = { params: { path: { id } }, body: { reason } };
      const { data, error: err } = kind === "decline" ? await api.orders.POST("/v1/parties/{id}/decline", args) : await api.orders.POST("/v1/parties/{id}/call-off", args);
      if (data) return onDone();
      setError(t(errorKey(err)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }
  return (
    <form onSubmit={(e) => void send(e)}>
      {kind === "call-off" ? <p>{t("party.r.callOffHint")}</p> : null}
      <div className="field">
        <label htmlFor={`why-${id}`}>{t("party.r.reason")}</label>
        <input id={`why-${id}`} autoFocus maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} />
      </div>
      {error ? (
        <p className="error" role="alert">
          {error}
        </p>
      ) : null}
      <div className="actions">
        <button className="btn btn-danger" disabled={busy || reason.trim().length < 3}>
          {t(kind === "decline" ? "party.r.decline" : "party.r.callOff")}
        </button>
        <button type="button" className="btn" onClick={onCancel}>
          {t("common.back")}
        </button>
      </div>
    </form>
  );
}

function Settings({ id, terms }: { id: string; terms: PartyTerms }) {
  const { api } = useSession();
  const { t } = useI18n();
  const qc = useQueryClient();
  const [on, setOn] = useState(terms.enabled);
  const [delivers, setDelivers] = useState(terms.delivers);
  const [notice, setNotice] = useState(String(terms.min_notice_hours));
  const [perDay, setPerDay] = useState(String(terms.max_per_day));
  const [min, setMin] = useState(String(terms.min_order_paise / 100));
  const save = useMutation({
    mutationFn: async (body: PartySettings) => {
      const { error } = await api.orders.PUT("/v1/parties/restaurants/{restaurantID}", { params: { path: { restaurantID: id } }, body });
      if (error) throw new Error(error.error.message);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["party-terms", id] }),
  });
  const number = (key: string, label: string, value: string, set: (v: string) => void, lo: number, hi: number) => (
    <div className="field">
      <label htmlFor={key}>{label}</label>
      <input
        id={key}
        type="number"
        required
        min={lo}
        max={hi}
        value={value}
        onChange={(e) => {
          set(e.target.value);
          save.reset();
        }}
      />
    </div>
  );
  return (
    <form
      className="panel"
      style={{ marginTop: 32 }}
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate({ enabled: on, delivers, min_notice_hours: Number(notice), max_per_day: Number(perDay), min_order_paise: toPaise(min) ?? 0 });
      }}
    >
      <label className="check">
        <input
          type="checkbox"
          checked={on}
          onChange={(e) => {
            setOn(e.target.checked);
            save.reset();
          }}
        />
        <strong>{t("party.r.settings")}</strong>
      </label>
      <p className="muted">{t("party.r.settingsHint")}</p>
      {on ? (
        <>
          <div className="party-settings">
            {number("p-notice", t("party.r.notice"), notice, setNotice, 12, 336)}
            {number("p-day", t("party.r.perDay"), perDay, setPerDay, 1, 50)}
            {number("p-min", t("party.r.min"), min, setMin, 0, 100000)}
          </div>
          <label className="check">
            <input
              type="checkbox"
              checked={delivers}
              onChange={(e) => {
                setDelivers(e.target.checked);
                save.reset();
              }}
            />
            {t("party.r.delivers")}
          </label>
          <p className="muted">{t("party.r.deliversHint")}</p>
        </>
      ) : null}
      {save.isError ? (
        <p className="error" role="alert">
          {t("common.error")}
        </p>
      ) : null}
      <button className="btn btn-primary" disabled={save.isPending}>
        {t("party.r.save")}
      </button>{" "}
      {save.isSuccess ? (
        <span className="ok" role="status">
          {t("party.r.saved")}
        </span>
      ) : null}
    </form>
  );
}
