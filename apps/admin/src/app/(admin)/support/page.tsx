"use client";

import type { SupportRules, Ticket, TicketDecision } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useEffect, useState, type FormEvent } from "react";

import { Empty, ErrorNote, Pill, rupees, when } from "@/components/ui";
import { refundUseText } from "@/lib/cancel";
import { useSession } from "@/lib/session";
import {
  DECISION_FAULTS,
  decisionProblem,
  deskState,
  ISSUES,
  previewCharge,
} from "@/lib/support";

type View = "open" | "disputed" | "all";

function apiError(error: unknown, fallback: string): Error {
  return new Error(
    (error as { error?: { message?: string } } | undefined)?.error?.message ??
      fallback,
  );
}

/**
 * Support desk (#27): complaints the rules couldn't refund on their own, and
 * restaurants disputing a charge. Oldest waiting first.
 */
export default function SupportPage() {
  const { api } = useSession();
  const [view, setView] = useState<View>("open");
  const [picked, setPicked] = useState<string | null>(null);
  const list = useQuery({
    queryKey: ["tickets", view],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/admin/tickets", {
        params: { query: { view, limit: 50 } },
        cache: "no-store",
      });
      if (!data) throw apiError(error, "Could not load complaints");
      return data;
    },
    refetchInterval: 30_000,
  });

  return (
    <main>
      <h1>Support desk</h1>
      <p className="muted">
        Small complaints are refunded automatically (see Settings → Complaints).
        These need a person: bigger claims, food quality, orders that
        didn&apos;t arrive, customers over their monthly refund limit, and
        restaurants that dispute a charge.
      </p>
      <div className="filters" role="tablist">
        {(
          [
            ["open", "Needs a decision"],
            ["disputed", "Restaurant disputes"],
            ["all", "All recent"],
          ] as const
        ).map(([k, label]) => (
          <button
            key={k}
            role="tab"
            aria-selected={view === k}
            aria-pressed={view === k}
            className="btn btn-small btn-chip"
            onClick={() => {
              setView(k);
              setPicked(null);
            }}
          >
            {label}
          </button>
        ))}
      </div>
      <div className="split">
        <section aria-label="Complaints">
          <ErrorNote error={list.error} />
          {list.data?.tickets.length === 0 ? (
            <Empty>
              {view === "all" ? "No complaints yet." : "Nothing waiting. Nice."}
            </Empty>
          ) : null}
          <ul className="inbox">
            {list.data?.tickets.map((t) => {
              const s = deskState(t);
              return (
                <li key={t.id}>
                  <button
                    className={`inbox-row${picked === t.id ? " on" : ""}`}
                    onClick={() => setPicked(t.id)}
                  >
                    <span className="inbox-head">
                      <strong>{t.order_code}</strong>
                      <Pill value={s.value} label={s.label} />
                      <span className="muted">{when(t.created_at)}</span>
                    </span>
                    <span className="muted">
                      {ISSUES[t.issue]}
                      {t.claimed_paise ? ` · ${rupees(t.claimed_paise)}` : ""}
                      {t.escalated_reason ? ` · ${t.escalated_reason}` : ""}
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        </section>
        <section aria-label="Complaint">
          {picked ? (
            <Detail key={picked} id={picked} />
          ) : (
            <Empty>Pick a complaint.</Empty>
          )}
        </section>
      </div>
    </main>
  );
}

function Detail({ id }: { id: string }) {
  const { api } = useSession();
  const ticket = useQuery({
    queryKey: ["ticket", id],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/tickets/{ticketID}", {
        params: { path: { ticketID: id } },
        cache: "no-store",
      });
      if (!data) throw apiError(error, "Could not load the complaint");
      return data;
    },
  });
  const orderId = ticket.data?.order_id;
  const order = useQuery({
    queryKey: ["order", orderId],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}", {
        params: { path: { id: orderId! } },
        cache: "no-store",
      });
      if (!data) throw apiError(error, "Could not load the order");
      return data;
    },
    enabled: !!orderId,
  });
  const rules = useQuery({
    queryKey: ["support-rules"],
    queryFn: async () => {
      const { data, error } = await api.orders.GET(
        "/v1/admin/settings/support",
        { cache: "no-store" },
      );
      if (!data) throw apiError(error, "Could not load complaint settings");
      return data;
    },
    staleTime: 60_000,
  });

  const t = ticket.data;
  if (!t) return <ErrorNote error={ticket.error} />;
  const s = deskState(t);
  return (
    <div className="panel">
      <h2>
        {t.order_code} · {ISSUES[t.issue]}{" "}
        <Pill value={s.value} label={s.label} />
      </h2>
      <p className="muted">
        Reported {when(t.created_at)} ·{" "}
        <Link href={`/orders/${t.order_id}`}>Open the order</Link>
        {t.reply_by && t.status === "open"
          ? ` · reply by ${when(t.reply_by)}`
          : ""}
      </p>
      {t.escalated_reason &&
        (t.status === "open" ? (
          <p className="bad-text">Why it&apos;s here: {t.escalated_reason}</p>
        ) : (
          <p className="muted">Sent to a person because: {t.escalated_reason}</p>
        ))}
      {t.items.length > 0 && (
        <table className="grid">
          <tbody>
            {t.items.map((i) => (
              <tr key={i.line_no}>
                <td>
                  {i.quantity} × {i.name}
                </td>
                <td>{rupees(i.unit_price_paise * i.quantity)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <p>
        Claimed: <strong>{rupees(t.claimed_paise)}</strong>
        {order.data
          ? ` of an order worth ${rupees(order.data.bill.total_paise)} (${order.data.payment_method})`
          : ""}
      </p>
      {t.note && <blockquote className="note">“{t.note}”</blockquote>}
      {t.photos > 0 && <Photos id={t.id} count={t.photos} />}
      {t.refund_use && (
        <p className="muted">This customer: {refundUseText(t.refund_use)}.</p>
      )}
      {t.status !== "open" && (
        <p>
          Decided:{" "}
          {t.status === "rejected"
            ? "no refund"
            : `${rupees(t.refund_paise)} to ${t.refund_to === "source" ? "original payment" : "wallet"}`}
          {t.fault ? `, fault: ${t.fault}` : ""}
          {t.auto ? " (automatic)" : ""}.{" "}
          {t.restaurant_charge_paise > 0
            ? `Restaurant charged ${rupees(t.restaurant_charge_paise)}.`
            : ""}
          {t.resolution_note ? ` Note: “${t.resolution_note}”` : ""}
        </p>
      )}
      {t.status === "open" && order.data && rules.data && (
        <DecideForm
          t={t}
          totalPaise={order.data.bill.total_paise}
          foodPaise={
            order.data.bill.items_total_paise -
            (order.data.bill.restaurant_discount_paise ?? 0)
          }
          rules={rules.data}
          online={order.data.payment_method === "online"}
        />
      )}
      {t.restaurant_status === "disputed" && <DisputeForm t={t} />}
    </div>
  );
}

function DecideForm({
  t,
  totalPaise,
  foodPaise,
  rules,
  online,
}: {
  t: Ticket;
  totalPaise: number;
  foodPaise: number;
  rules: SupportRules;
  online: boolean;
}) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [amount, setAmount] = useState(String(t.claimed_paise / 100));
  const [fault, setFault] = useState<TicketDecision["fault"]>("restaurant");
  const [to, setTo] = useState<"wallet" | "source">(
    t.refund_to === "source" ? "source" : "wallet",
  );
  const [note, setNote] = useState("");
  const [tried, setTried] = useState(false);
  const refund = Math.round(Number(amount || 0) * 100);
  const problem = decisionProblem({ rupees: amount, note }, totalPaise);
  const charge = previewCharge(
    refund,
    foodPaise,
    fault,
    rules.restaurant_charge_pct,
  );

  const decide = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.orders.POST(
        "/v1/admin/tickets/{ticketID}/decide",
        {
          params: { path: { ticketID: t.id } },
          body: {
            refund_paise: refund,
            refund_to: online ? to : "wallet",
            fault,
            note: note.trim(),
          },
        },
      );
      if (!data) throw apiError(error, "Could not save the decision");
      return data;
    },
    onSuccess: (d) => {
      qc.setQueryData(["ticket", t.id], d);
      void qc.invalidateQueries({ queryKey: ["tickets"] });
    },
  });

  function submit(e: FormEvent) {
    e.preventDefault();
    setTried(true);
    if (!problem) decide.mutate();
  }

  return (
    <form onSubmit={submit}>
      <h2>Decide</h2>
      <div className="form-grid">
        <label className="field">
          <span>Refund</span>
          <span className="with-unit">
            <span className="unit">₹</span>
            <input
              inputMode="decimal"
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
          </span>
          <small className="muted">0 turns the complaint down</small>
        </label>
        <label className="field">
          <span>Whose fault</span>
          <select
            value={fault}
            onChange={(e) =>
              setFault(e.target.value as TicketDecision["fault"])
            }
          >
            {DECISION_FAULTS.map((f) => (
              <option key={f.value} value={f.value}>
                {f.label}
              </option>
            ))}
          </select>
          <small className="muted">
            {DECISION_FAULTS.find((f) => f.value === fault)?.hint}
          </small>
        </label>
        {online && (
          <label className="field">
            <span>Refund to</span>
            <select
              value={to}
              onChange={(e) => setTo(e.target.value as "wallet" | "source")}
            >
              <option value="wallet">Wallet (instant)</option>
              <option value="source">Original payment (5 to 7 days)</option>
            </select>
          </label>
        )}
      </div>
      <label className="field">
        <span>Note to the customer</span>
        <textarea
          rows={3}
          maxLength={500}
          value={note}
          onChange={(e) => setNote(e.target.value)}
          placeholder="Sorry about the missing raita. We've refunded it."
        />
      </label>
      <p className="muted">
        {refund > 0
          ? `The customer gets ${rupees(refund)} ${online && to === "source" ? "back on their original payment" : "in their wallet"}. `
          : "No refund. "}
        {charge > 0
          ? `${rupees(charge)} comes off the restaurant's next payout (they can dispute it).`
          : "Nothing is charged to the restaurant."}
      </p>
      {tried && problem && <p className="bad-text">{problem}</p>}
      <ErrorNote error={decide.error} />
      <div className="actions">
        <button className="btn btn-primary" disabled={decide.isPending}>
          {decide.isPending
            ? "Saving…"
            : refund > 0
              ? `Refund ${rupees(refund)}`
              : "Turn down"}
        </button>
      </div>
    </form>
  );
}

function DisputeForm({ t }: { t: Ticket }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [note, setNote] = useState("");
  const settle = useMutation({
    mutationFn: async (waive: boolean) => {
      const { data, error } = await api.orders.POST(
        "/v1/admin/tickets/{ticketID}/dispute",
        {
          params: { path: { ticketID: t.id } },
          body: { waive, note: note.trim() },
        },
      );
      if (!data) throw apiError(error, "Could not save");
      return data;
    },
    onSuccess: (d) => {
      qc.setQueryData(["ticket", t.id], d);
      void qc.invalidateQueries({ queryKey: ["tickets"] });
    },
  });
  return (
    <div>
      <h2>
        Restaurant disputes the {rupees(t.restaurant_charge_paise)} charge
      </h2>
      <blockquote className="note">“{t.restaurant_note}”</blockquote>
      <label className="field">
        <span>Note to the restaurant (optional)</span>
        <textarea
          rows={2}
          maxLength={500}
          value={note}
          onChange={(e) => setNote(e.target.value)}
        />
      </label>
      <ErrorNote error={settle.error} />
      <div className="actions">
        <button
          className="btn btn-primary"
          disabled={settle.isPending}
          onClick={() => settle.mutate(true)}
        >
          Give the charge back
        </button>
        <button
          className="btn"
          disabled={settle.isPending}
          onClick={() => settle.mutate(false)}
        >
          Keep the charge
        </button>
      </div>
      <p className="muted">The customer keeps their refund either way.</p>
    </div>
  );
}

/** Photos come through the signed-in API, so they're fetched and shown as blob URLs. */
function Photos({ id, count }: { id: string; count: number }) {
  const { api } = useSession();
  const [urls, setUrls] = useState<string[]>([]);
  useEffect(() => {
    let made: string[] = [];
    let live = true;
    void Promise.all(
      Array.from({ length: count }, (_, n) =>
        api.orders
          .GET("/v1/tickets/{ticketID}/photos/{n}", {
            params: { path: { ticketID: id, n } },
            parseAs: "blob",
            cache: "no-store",
          })
          .then((r) =>
            r.data instanceof Blob ? URL.createObjectURL(r.data) : "",
          ),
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
    <div className="actions">
      {urls.map((u, n) => (
        <a key={u} href={u} target="_blank" rel="noreferrer">
          <img
            src={u}
            alt={`Customer's photo ${n + 1}`}
            loading="lazy"
            style={{
              width: 140,
              height: 140,
              objectFit: "cover",
              borderRadius: 8,
            }}
          />
        </a>
      ))}
    </div>
  );
}
