"use client";

import type { Rating } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useState } from "react";

import { Empty, ErrorNote, when } from "@/components/ui";
import { useSession } from "@/lib/session";

type View = "pending" | "hidden";

function apiError(error: unknown, fallback: string): Error {
  return new Error(
    (error as { error?: { message?: string } } | undefined)?.error?.message ??
      fallback,
  );
}

/**
 * Review moderation (#28). Clean reviews go live at once; these held back
 * because they look like they have contact details or abuse (or because
 * Settings → Ratings and tips says to check every review). Stars always count.
 */
export default function ReviewsPage() {
  const { api } = useSession();
  const qc = useQueryClient();
  const [view, setView] = useState<View>("pending");
  const key = ["reviews", view];
  const list = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/admin/reviews", {
        params: { query: { view, limit: 100 } },
        cache: "no-store",
      });
      if (!data) throw apiError(error, "Could not load reviews");
      return data.reviews;
    },
    refetchInterval: 30_000,
  });

  // Optimistic: the review leaves the list at once and comes back if refused.
  const decide = useMutation({
    mutationFn: async ({ id, publish }: { id: string; publish: boolean }) => {
      const { data, error } = await api.orders.POST(
        "/v1/admin/reviews/{id}/moderate",
        { params: { path: { id } }, body: { publish } },
      );
      if (!data) throw apiError(error, "Could not save");
      return data;
    },
    onMutate: async ({ id }) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<Rating[]>(key);
      qc.setQueryData<Rating[]>(key, (l) =>
        l?.filter((r) => r.order_id !== id),
      );
      return { before };
    },
    onError: (_e, _v, c) => qc.setQueryData(key, c?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: ["reviews"] }),
  });

  return (
    <main>
      <h1>Reviews</h1>
      <p className="muted">
        Clean reviews go live at once. These were held back: they look like they
        have a phone number, a link, an email or rude words. Publish the fine
        ones, hide the rest. The stars count either way, and the customer and
        restaurant never see who decided.
      </p>
      <div className="filters" role="tablist">
        {(
          [
            ["pending", "Waiting"],
            ["hidden", "Hidden"],
          ] as const
        ).map(([k, label]) => (
          <button
            key={k}
            role="tab"
            aria-selected={view === k}
            aria-pressed={view === k}
            className="btn btn-small btn-chip"
            onClick={() => setView(k)}
          >
            {label}
          </button>
        ))}
      </div>
      <ErrorNote error={list.error ?? decide.error} />
      {list.data?.length === 0 ? (
        <Empty>
          {view === "pending" ? "Nothing waiting. Nice." : "No hidden reviews."}
        </Empty>
      ) : null}
      {list.data?.map((r) => (
        <section key={r.order_id} className="panel">
          <h2>
            {"★".repeat(r.food_stars)}
            <span className="muted">{"★".repeat(5 - r.food_stars)}</span> ·{" "}
            <Link href={`/orders/${r.order_id}`}>{r.order_code}</Link> ·{" "}
            <span className="muted">{when(r.updated_at)}</span>
          </h2>
          {r.flag_reason && (
            <p className="bad-text">Held because it {r.flag_reason}.</p>
          )}
          <blockquote className="note">“{r.review}”</blockquote>
          <div className="actions">
            {view === "pending" ? (
              <>
                <button
                  className="btn btn-primary"
                  onClick={() =>
                    decide.mutate({ id: r.order_id, publish: true })
                  }
                >
                  Publish
                </button>
                <button
                  className="btn"
                  onClick={() =>
                    decide.mutate({ id: r.order_id, publish: false })
                  }
                >
                  Hide
                </button>
              </>
            ) : (
              <button
                className="btn"
                onClick={() => decide.mutate({ id: r.order_id, publish: true })}
              >
                Publish after all
              </button>
            )}
          </div>
        </section>
      ))}
    </main>
  );
}
