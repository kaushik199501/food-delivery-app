"use client";

import type { GiftStatus } from "@fd/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { Empty, ErrorNote } from "@/components/ui";
import { useSession } from "@/lib/session";

const inr = (p: number) => `₹${(p / 100).toLocaleString("en-IN")}`;
const day = (at?: string) => (at ? new Date(at).toLocaleDateString("en-IN", { dateStyle: "medium" }) : "");
const PAGE = 25;
const STATUS: Record<Exclude<GiftStatus, "pending">, { label: string; pill: string }> = {
  active: { label: "Not used", pill: "warn" },
  redeemed: { label: "Used", pill: "ok" },
  cancelled: { label: "Taken back", pill: "bad" },
  expired: { label: "Expired", pill: "bad" },
};
type Filter = keyof typeof STATUS | "";

/** Gift cards sold, and what the unused ones still owe. Codes, names and messages stay private. */
export default function GiftCardsPage() {
  const { api } = useSession();
  const [status, setStatus] = useState<Filter>("");
  const [page, setPage] = useState(0);
  const list = useQuery({
    queryKey: ["gift-cards", status, page],
    placeholderData: (old) => old,
    queryFn: async () => {
      const { data } = await api.orders.GET("/v1/admin/gift-cards", { params: { query: { limit: PAGE, offset: page * PAGE, ...(status ? { status } : {}) } } });
      if (!data) throw new Error("Could not load the gift cards");
      return data;
    },
  });
  const d = list.data;
  return (
    <main>
      <h1>Gift cards</h1>
      <p className="muted">
        Bought online for ₹100 to ₹10,000 and added in full to the wallet of whoever has the code. Unused cards expire after 12 months; buyers can take one back within 7 days.
      </p>
      {d && (
        <p>
          <strong>{inr(d.unused_paise)}</strong> owed on {d.unused_cards} unused {d.unused_cards === 1 ? "card" : "cards"}
        </p>
      )}
      <div className="field" style={{ maxWidth: 220 }}>
        <label htmlFor="g-status">Show</label>
        <select id="g-status" value={status} onChange={(e) => (setStatus(e.target.value as Filter), setPage(0))}>
          <option value="">All cards</option>
          {Object.entries(STATUS).map(([k, v]) => (
            <option key={k} value={k}>
              {v.label}
            </option>
          ))}
        </select>
      </div>
      {list.isLoading && <p className="muted">Loading…</p>}
      {list.isError && <ErrorNote error={list.error} />}
      {d && d.cards.length === 0 && <Empty>No gift cards here.</Empty>}
      {d && d.cards.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>Card</th>
              <th>Amount</th>
              <th>Bought</th>
              <th>Status</th>
              <th>Expires</th>
              <th>Closed</th>
            </tr>
          </thead>
          <tbody>
            {d.cards.map((c) => (
              <tr key={c.id}>
                <td title={`Buyer ${c.buyer_id}`}>{c.id.slice(0, 8)}</td>
                <td>{inr(c.amount_paise)}</td>
                <td>{day(c.bought_at)}</td>
                <td>{c.status === "pending" ? null : <span className={`pill pill-${STATUS[c.status].pill}`}>{STATUS[c.status].label}</span>}</td>
                <td>{day(c.expires_at)}</td>
                <td>{day(c.closed_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {d && (page > 0 || d.has_more) && (
        <div className="row" style={{ marginTop: 12 }}>
          <button className="btn btn-small" disabled={page === 0} onClick={() => setPage(page - 1)}>
            Newer
          </button>
          <button className="btn btn-small" disabled={!d.has_more} onClick={() => setPage(page + 1)}>
            Older
          </button>
        </div>
      )}
    </main>
  );
}
