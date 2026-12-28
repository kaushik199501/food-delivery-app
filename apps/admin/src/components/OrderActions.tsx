"use client";

import type { Order } from "@fd/api-client";
import { useMutation } from "@tanstack/react-query";
import { useState } from "react";

import { ErrorNote, rupees } from "@/components/ui";
import { hasAny } from "@/lib/access";
import { maxRefund, parseRupees } from "@/lib/orderActions";
import { useSession } from "@/lib/session";

const FAULTS = [
  { value: "restaurant", label: "The restaurant (they're charged their share)" },
  { value: "rider", label: "The rider" },
  { value: "platform", label: "Us" },
  { value: "none", label: "Nobody: goodwill" },
] as const;

/**
 * Manual order actions (#30): move a trip to another rider before pickup, and
 * refund a delivered order without waiting for a complaint. Each opens a
 * small form so nothing happens on one stray click.
 */
export function OrderActions({ o, onDone }: { o: Order; onDone: () => void }) {
  const { tokens } = useSession();
  const roles = tokens?.user.roles ?? [];
  const canReassign = hasAny(roles, "staff_ops", "staff_support") && o.rider_id && ["accepted", "ready"].includes(o.status);
  const canRefund = hasAny(roles, "staff_support") && o.status === "delivered" && maxRefund(o) > 0;
  if (!canReassign && !canRefund) return null;
  return (
    <div className="actions">
      {canReassign && <Reassign o={o} onDone={onDone} />}
      {canRefund && <Refund o={o} onDone={onDone} />}
    </div>
  );
}

function Reassign({ o, onDone }: { o: Order; onDone: () => void }) {
  const { api } = useSession();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const go = useMutation({
    mutationFn: async () => {
      const { error } = await api.dispatch.POST("/v1/dispatch/admin/orders/{orderID}/reassign", {
        params: { path: { orderID: o.id } },
        body: { reason: reason.trim() },
      });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: () => {
      setOpen(false);
      setReason("");
      onDone();
    },
  });
  if (!open)
    return (
      <button className="btn" onClick={() => setOpen(true)}>
        Give to another rider…
      </button>
    );
  return (
    <form
      className="panel"
      onSubmit={(e) => {
        e.preventDefault();
        go.mutate();
      }}
    >
      <h2 style={{ marginTop: 0 }}>Give this trip to another rider</h2>
      <p className="muted">The current rider loses the trip and isn&apos;t offered it again. Nearby riders get it straight away.</p>
      <div className="field">
        <label htmlFor="ra-reason">Why</label>
        <input id="ra-reason" autoFocus maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="e.g. Rider's scooter broke down" />
      </div>
      <ErrorNote error={go.error} />
      <div className="actions">
        <button className="btn btn-primary" disabled={!reason.trim() || go.isPending}>
          {go.isPending ? "Moving…" : "Give to another rider"}
        </button>
        <button type="button" className="btn" onClick={() => setOpen(false)}>
          Keep this rider
        </button>
      </div>
    </form>
  );
}

function Refund({ o, onDone }: { o: Order; onDone: () => void }) {
  const { api } = useSession();
  const [open, setOpen] = useState(false);
  const [amount, setAmount] = useState("");
  const [fault, setFault] = useState<(typeof FAULTS)[number]["value"] | "">("");
  const [note, setNote] = useState("");
  const [to, setTo] = useState<"wallet" | "source">("wallet");
  const max = maxRefund(o);
  const paise = parseRupees(amount);
  const go = useMutation({
    mutationFn: async () => {
      const { error } = await api.orders.POST("/v1/admin/orders/{id}/refund", {
        params: { path: { id: o.id } },
        body: { refund_paise: paise!, fault: fault as "none", note: note.trim(), ...(o.payment_method === "cod" ? {} : { refund_to: to }) },
      });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: () => {
      setOpen(false);
      onDone();
    },
  });
  if (!open)
    return (
      <button className="btn" onClick={() => setOpen(true)}>
        Refund…
      </button>
    );
  const valid = paise !== null && paise > 0 && paise <= max && fault !== "" && note.trim() !== "";
  return (
    <form
      className="panel"
      onSubmit={(e) => {
        e.preventDefault();
        go.mutate();
      }}
    >
      <h2 style={{ marginTop: 0 }}>Refund this order</h2>
      <p className="muted">Up to {rupees(max)}. It shows in the Support desk like a complaint.</p>
      <div className="field">
        <label htmlFor="rf-amount">Amount (₹)</label>
        <input id="rf-amount" inputMode="decimal" autoFocus value={amount} onChange={(e) => setAmount(e.target.value)} placeholder="e.g. 120" />
        {paise !== null && paise > max && <span className="bad-text">That&apos;s more than was paid.</span>}
      </div>
      <fieldset className="field">
        <legend>Whose fault was it?</legend>
        {FAULTS.map((f) => (
          <label key={f.value} style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 36 }}>
            <input type="radio" name="rf-fault" checked={fault === f.value} onChange={() => setFault(f.value)} /> {f.label}
          </label>
        ))}
      </fieldset>
      {o.payment_method !== "cod" && (
        <div className="field">
          <label htmlFor="rf-to">Send it to</label>
          <select id="rf-to" value={to} onChange={(e) => setTo(e.target.value as "wallet" | "source")}>
            <option value="wallet">Wallet (at once)</option>
            <option value="source">Their bank or card (3-5 days)</option>
          </select>
        </div>
      )}
      <div className="field">
        <label htmlFor="rf-note">Note for the customer</label>
        <input id="rf-note" maxLength={500} value={note} onChange={(e) => setNote(e.target.value)} placeholder="e.g. Sorry your food arrived cold." />
      </div>
      <ErrorNote error={go.error} />
      <div className="actions">
        <button className="btn btn-primary" disabled={!valid || go.isPending}>
          {go.isPending ? "Refunding…" : paise ? `Refund ${rupees(paise)}` : "Refund"}
        </button>
        <button type="button" className="btn" onClick={() => setOpen(false)}>
          Don&apos;t refund
        </button>
      </div>
    </form>
  );
}
