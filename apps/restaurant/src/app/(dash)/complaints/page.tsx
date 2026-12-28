"use client";

import type { Ticket } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { chargeState, ISSUE_KEY, sortForAnswer } from "@/lib/complaints";
import { useI18n } from "@/lib/i18n";
import { useRestaurant } from "@/lib/restaurant";
import { useSession } from "@/lib/session";

type List = { tickets: Ticket[]; has_more: boolean; awaiting_answer: number };

/**
 * Complaints (#27): what customers reported, what was refunded, and the
 * charge taken from the next payout. Accept it, or dispute it with a reason
 * and our support team decides.
 */
export default function ComplaintsPage() {
  const { api } = useSession();
  const { t } = useI18n();
  const restaurant = useRestaurant();
  const key = ["complaints", restaurant.id];

  const list = useQuery({
    queryKey: key,
    queryFn: async (): Promise<List> => {
      const { data, error } = await api.orders.GET("/v1/restaurants/{restaurantID}/tickets", {
        params: { path: { restaurantID: restaurant.id }, query: { limit: 50 } },
        cache: "no-store",
      });
      if (error) throw new Error(error.error.message);
      return data;
    },
  });

  return (
    <main className="page" style={{ maxWidth: 760 }}>
      <h1 style={{ marginTop: 0 }}>{t("rest.comp.title")}</h1>
      <p className="muted">{t("rest.comp.hint")}</p>
      {list.isError && <p className="error">{t("common.error")}</p>}
      {list.isPending && <p className="muted">{t("common.wait")}</p>}
      {list.data && list.data.awaiting_answer > 0 && (
        <p className="banner banner-warn" role="status">
          {t("rest.comp.waiting", { count: list.data.awaiting_answer })}
        </p>
      )}
      {list.data?.tickets.length === 0 && <p className="empty">{t("rest.comp.none")}</p>}
      {list.data && sortForAnswer(list.data.tickets).map((tk) => <Complaint key={tk.id} tk={tk} listKey={key} />)}
    </main>
  );
}

function Complaint({ tk, listKey }: { tk: Ticket; listKey: unknown[] }) {
  const { api } = useSession();
  const { t, money, locale } = useI18n();
  const qc = useQueryClient();
  const [open, setOpen] = useState(tk.restaurant_status === "pending");
  const [disputing, setDisputing] = useState(false);
  const [note, setNote] = useState("");
  const state = chargeState(tk);
  const when = new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "short", hour: "numeric", minute: "2-digit" }).format(
    new Date(tk.created_at),
  );

  // Optimistic: the card shows the answer at once and rolls back if refused.
  const respond = useMutation({
    mutationFn: async (accept: boolean) => {
      const { data, error } = await api.orders.POST("/v1/tickets/{ticketID}/respond", {
        params: { path: { ticketID: tk.id } },
        body: { accept, note: accept ? "" : note.trim() },
      });
      if (error) throw new Error(error.error.code);
      return data;
    },
    onMutate: async (accept) => {
      await qc.cancelQueries({ queryKey: listKey });
      const before = qc.getQueryData<List>(listKey);
      qc.setQueryData<List>(listKey, (l) =>
        l
          ? {
              ...l,
              awaiting_answer: Math.max(0, l.awaiting_answer - 1),
              tickets: l.tickets.map((x) =>
                x.id === tk.id ? { ...x, restaurant_status: accept ? "accepted" : "disputed", restaurant_note: note.trim() } : x,
              ),
            }
          : l,
      );
      return { before };
    },
    onError: (_e, _v, c) => qc.setQueryData(listKey, c?.before),
    onSuccess: () => setDisputing(false),
    onSettled: () => qc.invalidateQueries({ queryKey: listKey }),
  });

  return (
    <section className="card">
      <button
        className="card-head"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        style={{ width: "100%", background: "none", border: 0, padding: 0, cursor: "pointer", textAlign: "left", font: "inherit" }}
      >
        <span>
          <span className="code">{tk.order_code}</span> <span className="muted">· {t(ISSUE_KEY[tk.issue])}</span>
          <br />
          <span className="age">{when}</span>
        </span>
        <span style={{ textAlign: "right" }}>
          {tk.restaurant_charge_paise > 0 && <strong>− {money(tk.restaurant_charge_paise)} </strong>}
          <span className={state.cls}>{t(state.key)}</span>
        </span>
      </button>
      {open && (
        <>
          {tk.items.length > 0 && (
            <ul className="items">
              {tk.items.map((i) => (
                <li key={i.line_no}>
                  <span className="qty">{i.quantity}×</span> {i.name}
                </li>
              ))}
            </ul>
          )}
          {tk.note && <p className="note">“{tk.note}”</p>}
          {tk.photos > 0 && <Photos id={tk.id} count={tk.photos} />}
          <table className="money">
            <tbody>
              <tr>
                <td>{t("rest.comp.refunded")}</td>
                <td>{money(tk.refund_paise)}</td>
              </tr>
              <tr className="total">
                <td>{t("rest.comp.charge")}</td>
                <td>{tk.restaurant_charge_paise > 0 ? `− ${money(tk.restaurant_charge_paise)}` : money(0)}</td>
              </tr>
            </tbody>
          </table>
          {tk.resolution_note && tk.status !== "open" && <p className="muted">{t("rest.comp.supportSaid", { note: tk.resolution_note })}</p>}
          {tk.restaurant_note && <p className="muted">{t("rest.comp.youSaid", { note: tk.restaurant_note })}</p>}
          {tk.restaurant_status === "pending" &&
            (disputing ? (
              <div className="field">
                <label htmlFor={`why-${tk.id}`}>{t("rest.comp.why")}</label>
                <textarea
                  id={`why-${tk.id}`}
                  rows={3}
                  maxLength={500}
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                  placeholder={t("rest.comp.whyHint")}
                  style={{ borderRadius: 10, border: "1px solid var(--line)", padding: 10 }}
                />
                <div className="row-actions">
                  <button className="btn btn-primary" disabled={!note.trim() || respond.isPending} onClick={() => respond.mutate(false)}>
                    {t("rest.comp.sendDispute")}
                  </button>
                  <button className="btn" onClick={() => setDisputing(false)}>
                    {t("common.cancel")}
                  </button>
                </div>
              </div>
            ) : (
              <div className="row-actions">
                <button className="btn btn-ok" disabled={respond.isPending} onClick={() => respond.mutate(true)}>
                  {t("rest.comp.accept")}
                </button>
                <button className="btn" onClick={() => setDisputing(true)}>
                  {t("rest.comp.dispute")}
                </button>
              </div>
            ))}
          {respond.isError && <p className="error">{t("common.error")}</p>}
        </>
      )}
    </section>
  );
}

/** Complaint photos load only when the card is opened (they need the signed-in fetch). */
function Photos({ id, count }: { id: string; count: number }) {
  const { api } = useSession();
  const { t } = useI18n();
  const [urls, setUrls] = useState<string[]>([]);
  useEffect(() => {
    let made: string[] = [];
    let live = true;
    void Promise.all(
      Array.from({ length: count }, (_, n) =>
        api.orders
          .GET("/v1/tickets/{ticketID}/photos/{n}", { params: { path: { ticketID: id, n } }, parseAs: "blob" })
          .then((r) => (r.data instanceof Blob ? URL.createObjectURL(r.data) : "")),
      ),
    ).then((u) => {
      made = u.filter(Boolean);
      if (live) setUrls(made);
      else made.forEach((x) => URL.revokeObjectURL(x));
    });
    return () => {
      live = false;
      made.forEach((x) => URL.revokeObjectURL(x));
    };
  }, [api, id, count]);
  return (
    <div className="row-actions">
      {urls.map((u, n) => (
        <a key={u} href={u} target="_blank" rel="noreferrer">
          <img src={u} alt={t("rest.comp.photo", { n: n + 1 })} loading="lazy" style={{ width: 120, height: 120, objectFit: "cover", borderRadius: 8 }} />
        </a>
      ))}
    </div>
  );
}
