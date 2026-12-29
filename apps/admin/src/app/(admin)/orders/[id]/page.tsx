"use client";

import type { Order } from "@fd/api-client";
import { useOne } from "@refinedev/core";
import Link from "next/link";
import { useParams } from "next/navigation";

import { ErrorNote, Pill, rupees, when } from "@/components/ui";
import { CancelOrder } from "@/components/CancelOrder";
import { OrderActions } from "@/components/OrderActions";
import { outcomeText } from "@/lib/cancel";
import { payLabel } from "@/lib/payments";

export default function OrderShow() {
  const { id } = useParams<{ id: string }>();
  const { query } = useOne<Order>({ resource: "orders", id, queryOptions: { refetchInterval: 15_000 } });
  const o = query.data?.data;
  if (query.isLoading) return <p className="muted">Loading…</p>;
  if (!o) return <ErrorNote error={query.error ?? { message: "Order not found" }} />;

  const b = o.bill;
  const lines: [string, number][] = [
    ["Items", b.items_total_paise],
    ["Delivery fee", b.delivery_fee_paise],
    ["Platform fee", b.platform_fee_paise],
  ];
  if (b.surge_fee_paise) lines.push([`Surge fee (${b.surge_reason?.replace("_", " ") ?? "surge"})`, b.surge_fee_paise]);
  if (b.small_cart_fee_paise) lines.push(["Small-cart fee", b.small_cart_fee_paise]);
  lines.push([`Taxes (food ${rupees(b.food_tax_paise)}, fees ${rupees(b.tax_paise - b.food_tax_paise)})`, b.tax_paise], ["Tip", b.tip_paise]);
  if (b.discount_paise) {
    const who = b.restaurant_discount_paise ? ` · restaurant pays ${rupees(b.restaurant_discount_paise)}` : "";
    if (b.member_saving_paise) lines.push(["Membership savings", -b.member_saving_paise]);
    if (b.discount_paise > b.member_saving_paise) lines.push([`Discount ${b.coupon_code ?? ""}${who}`, b.member_saving_paise - b.discount_paise]);
  }

  return (
    <>
      <p>
        <Link href="/orders">‹ Orders</Link>
      </p>
      <h1>
        Order <span className="code">{o.code}</span> <Pill value={o.status} />
      </h1>
      <div className="cols">
        <section className="panel">
          <h2>Restaurant</h2>
          <p>
            <Link href={`/restaurants/${o.restaurant_id}`}>{o.restaurant_name}</Link>
          </p>
          <h2>Customer</h2>
          {o.scheduled_for && <p>Wanted at {when(o.scheduled_for)}</p>}
          <p>
            {o.fulfilment === "pickup" ? "Collects at the restaurant" : o.delivery_address}
            {o.party_id && <Link href="/parties"> (party order)</Link>}
          </p>
          {o.receiver && (
            <p>
              For {o.receiver.name}, {o.receiver.phone}
              {o.receiver.hide_bill ? " (bill hidden)" : ""}
            </p>
          )}
          {o.delivery_note && <p className="note">{o.delivery_note}</p>}
          <h2>Rider</h2>
          <p>
            {o.fulfilment !== "delivery" ? (
              <span className="muted">Not needed, {o.fulfilment === "pickup" ? "the customer collects" : "the restaurant brings it"}</span>
            ) : o.rider_id ? <code>{o.rider_id}</code> : <span className="muted">Not assigned</span>}{" "}
            {o.fulfilment === "delivery" && ["accepted", "ready", "picked_up"].includes(o.status) && <Link href={`/live?order=${o.id}`}>See on the live map</Link>}
          </p>
          {o.cancel_reason && (
            <>
              <h2>Reason</h2>
              <p>{o.cancel_reason}</p>
              {outcomeText(o).map((l) => (
                <p key={l} className="muted" style={{ margin: "2px 0" }}>
                  {l}
                </p>
              ))}
            </>
          )}
          {o.arrive_by && <p className="muted">Promised by {when(o.arrive_by)}</p>}
          {["awaiting_payment", "scheduled", "placed", "accepted", "ready", "picked_up"].includes(o.status) && (
            <CancelOrder o={o} onDone={() => void query.refetch()} />
          )}
          <OrderActions o={o} onDone={() => void query.refetch()} />
        </section>
        <section className="panel">
          <h2>Items</h2>
          <table className="grid compact">
            <tbody>
              {o.items.map((l, n) => (
                <tr key={`${l.item_id}-${n}`}>
                  <td>
                    {l.quantity} × {l.name}
                    {l.options && <div className="muted">{l.options}</div>}
                  </td>
                  <td className="num">{rupees(l.unit_price_paise * l.quantity)}</td>
                </tr>
              ))}
              {lines.map(([k, v]) => (
                <tr key={k} className="muted">
                  <td>{k}</td>
                  <td className="num">{rupees(v)}</td>
                </tr>
              ))}
              <tr>
                <th>Total</th>
                <th className="num">{rupees(b.total_paise)}</th>
              </tr>
            </tbody>
          </table>
          <p className="muted">
            {payLabel(o)}
            {o.status === "awaiting_payment" && o.payment_expires_at ? ` · cancelled at ${when(o.payment_expires_at)} if still unpaid` : ""}
          </p>
        </section>
        <section className="panel">
          <h2>Timeline</h2>
          <ol className="timeline">
            {(o.history ?? []).map((h, i) => (
              <li key={i}>
                <Pill value={h.status} /> <span className="muted">by {h.by}</span> · {when(h.at)}
                {h.note ? <div className="muted">{h.note}</div> : null}
              </li>
            ))}
          </ol>
        </section>
      </div>
    </>
  );
}
