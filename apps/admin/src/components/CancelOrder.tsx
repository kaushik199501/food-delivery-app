"use client";

import type { Fault, Order, Safeguards } from "@fd/api-client";
import { useOne } from "@refinedev/core";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { ErrorNote } from "@/components/ui";
import { FAULTS, previewCancel, refundUseText } from "@/lib/cancel";
import { useSession } from "@/lib/session";

/** Cancel an open order: why, who caused it, and a preview of the money before confirming. */
export function CancelOrder({ o, onDone }: { o: Order; onDone: () => void }) {
  const { api } = useSession();
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [fault, setFault] = useState<Fault | "">("");
  const [refundTo, setRefundTo] = useState<"source" | "wallet">("source");
  const rules = useOne<Safeguards & { id: string }>({ resource: "settings", id: "safeguards", queryOptions: { enabled: open } });
  const use = useQuery({
    queryKey: ["refund-use", o.customer_id],
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/customers/{customerID}/refunds", { params: { path: { customerID: o.customer_id! } } });
      return data ?? null;
    },
    enabled: open && !!o.customer_id,
  });
  const cancel = useMutation({
    mutationFn: async () => {
      const { error } = await api.orders.POST("/v1/admin/orders/{id}/cancel", {
        params: { path: { id: o.id } },
        body: { reason: reason.trim(), fault: fault as Fault, ...(o.payment_method === "online" ? { refund_to: refundTo } : {}) },
      });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: () => {
      setOpen(false);
      void qc.invalidateQueries({ queryKey: ["refund-use", o.customer_id] });
      onDone();
    },
  });

  if (!open) {
    return (
      <button className="btn btn-danger" onClick={() => setOpen(true)}>
        Cancel order…
      </button>
    );
  }
  const preview = fault && rules.query.data ? previewCancel(o, fault, rules.query.data.data) : [];
  const refunds = preview.some((p) => p.includes("gets"));
  return (
    <form
      className="panel"
      onSubmit={(e) => {
        e.preventDefault();
        cancel.mutate();
      }}
    >
      <h2 style={{ marginTop: 0 }}>Cancel this order</h2>
      <div className="field">
        <label htmlFor="c-reason">Reason (the customer sees it)</label>
        <input id="c-reason" autoFocus maxLength={200} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="e.g. No rider could reach the restaurant" />
      </div>
      <fieldset className="field">
        <legend>Who caused it?</legend>
        {FAULTS.map((f) => (
          <label key={f.value} style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 36 }}>
            <input type="radio" name="fault" value={f.value} checked={fault === f.value} onChange={() => setFault(f.value)} /> {f.label}
          </label>
        ))}
      </fieldset>
      {preview.length ? (
        <ul className="banner banner-warn" aria-live="polite" style={{ paddingLeft: 28 }}>
          {preview.map((p) => (
            <li key={p}>{p}</li>
          ))}
        </ul>
      ) : null}
      {refunds && o.payment_method === "online" ? (
        <div className="field">
          <label htmlFor="c-to">Refund to</label>
          <select id="c-to" value={refundTo} onChange={(e) => setRefundTo(e.target.value as "source" | "wallet")}>
            <option value="source">Original payment (3-5 working days)</option>
            <option value="wallet">Customer&apos;s wallet (instant)</option>
          </select>
        </div>
      ) : null}
      {use.data ? <p className={use.data.over ? "error" : "muted"}>Customer so far: {refundUseText(use.data)}{use.data.over ? " (over the limit)" : ""}</p> : null}
      <ErrorNote error={cancel.error} />
      <div className="row">
        <button className="btn btn-danger" disabled={!reason.trim() || !fault || cancel.isPending}>
          {cancel.isPending ? "Cancelling…" : "Cancel the order"}
        </button>
        <button type="button" className="btn" onClick={() => setOpen(false)}>
          Keep it
        </button>
      </div>
    </form>
  );
}
