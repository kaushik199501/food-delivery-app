"use client";

import type { Rating, RestaurantRatings } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useRestaurant } from "@/lib/restaurant";
import { useSession } from "@/lib/session";

/**
 * Reviews (#28): the restaurant's rating, how the stars spread, and what
 * customers wrote. Replies are public, under the review.
 */
export default function ReviewsPage() {
  const { api } = useSession();
  const { t } = useI18n();
  const restaurant = useRestaurant();
  const key = ["ratings", restaurant.id];
  const [onlyText, setOnlyText] = useState(false);

  const list = useQuery({
    queryKey: key,
    queryFn: async (): Promise<RestaurantRatings> => {
      const { data, error } = await api.orders.GET(
        "/v1/restaurants/{restaurantID}/ratings",
        {
          params: {
            path: { restaurantID: restaurant.id },
            query: { limit: 100 },
          },
          cache: "no-store",
        },
      );
      if (error) throw new Error(error.error.message);
      return data;
    },
  });
  const sum = list.data?.summary;
  const shown = (list.data?.ratings ?? []).filter((r) => !onlyText || r.review);

  return (
    <main className="page" style={{ maxWidth: 760 }}>
      <h1 style={{ marginTop: 0 }}>{t("rest.rev.title")}</h1>
      <p className="muted">{t("rest.rev.hint")}</p>
      {list.isError && <p className="error">{t("common.error")}</p>}
      {list.isPending && <p className="muted">{t("common.wait")}</p>}
      {sum && sum.rating_count > 0 && (
        <section
          className="card"
          style={{
            display: "flex",
            gap: 24,
            alignItems: "center",
            flexWrap: "wrap",
          }}
        >
          <div style={{ textAlign: "center" }}>
            <div style={{ fontSize: 36, fontWeight: 800 }}>
              {sum.rating.toFixed(1)} ★
            </div>
            <div className="muted">
              {t("rest.rev.count", { count: sum.rating_count })}
            </div>
          </div>
          <div style={{ flex: 1, minWidth: 220 }}>
            {[5, 4, 3, 2, 1].map((n) => {
              const c = sum.stars[n - 1] ?? 0;
              return (
                <div
                  key={n}
                  style={{ display: "flex", gap: 8, alignItems: "center" }}
                  aria-label={t("rest.rev.bar", { stars: n, count: c })}
                >
                  <span style={{ width: 28 }}>{n}★</span>
                  <span
                    style={{
                      flex: 1,
                      height: 8,
                      background: "var(--bg)",
                      borderRadius: 4,
                      overflow: "hidden",
                    }}
                  >
                    <span
                      style={{
                        display: "block",
                        height: 8,
                        width: `${Math.round((c / sum.rating_count) * 100)}%`,
                        background:
                          n >= 4
                            ? "var(--ok)"
                            : n === 3
                              ? "#d98e04"
                              : "var(--danger)",
                      }}
                    />
                  </span>
                  <span
                    className="muted"
                    style={{ width: 36, textAlign: "right" }}
                  >
                    {c}
                  </span>
                </div>
              );
            })}
          </div>
        </section>
      )}
      {list.data && list.data.ratings.length === 0 && (
        <p className="empty">{t("rest.rev.none")}</p>
      )}
      {list.data && list.data.ratings.length > 0 && (
        <label className="check" style={{ margin: "8px 0 12px" }}>
          <input
            type="checkbox"
            checked={onlyText}
            onChange={(e) => setOnlyText(e.target.checked)}
          />{" "}
          {t("rest.rev.onlyText")}
        </label>
      )}
      {shown.map((r) => (
        <Review key={r.order_id} r={r} listKey={key} />
      ))}
    </main>
  );
}

function Review({ r, listKey }: { r: Rating; listKey: unknown[] }) {
  const { api } = useSession();
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const [writing, setWriting] = useState(false);
  const [text, setText] = useState(r.reply);
  const when = new Intl.DateTimeFormat(`${locale}-IN`, {
    day: "numeric",
    month: "short",
    hour: "numeric",
    minute: "2-digit",
  }).format(new Date(r.created_at));
  const tone =
    r.food_stars >= 4
      ? "pill-ok"
      : r.food_stars === 3
        ? "pill-warn"
        : "pill-bad";

  // Optimistic: the reply shows at once and rolls back if refused.
  const reply = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.orders.POST("/v1/ratings/{id}/reply", {
        params: { path: { id: r.order_id } },
        body: { text: text.trim() },
      });
      if (error) throw new Error(error.error.code);
      return data;
    },
    onMutate: async () => {
      await qc.cancelQueries({ queryKey: listKey });
      const before = qc.getQueryData<RestaurantRatings>(listKey);
      qc.setQueryData<RestaurantRatings>(listKey, (l) =>
        l
          ? {
              ...l,
              ratings: l.ratings.map((x) =>
                x.order_id === r.order_id
                  ? {
                      ...x,
                      reply: text.trim(),
                      reply_at: new Date().toISOString(),
                    }
                  : x,
              ),
            }
          : l,
      );
      setWriting(false);
      return { before };
    },
    onError: (_e, _v, c) => {
      qc.setQueryData(listKey, c?.before);
      setWriting(true);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: listKey }),
  });

  return (
    <section className="card">
      <div className="card-head">
        <span>
          <span className={`pill ${tone}`}>{r.food_stars} ★</span>{" "}
          <span className="muted">{r.order_code}</span>
        </span>
        <span className="age">{when}</span>
      </div>
      {r.food_tags.length > 0 && (
        <p className="muted" style={{ margin: "0 0 6px" }}>
          {r.food_tags.map((x) => t(`rate.tag.${x}` as never)).join(" · ")}
        </p>
      )}
      {r.review_status === "hidden" ? (
        <p className="muted">{t("rest.rev.hiddenText")}</p>
      ) : r.review ? (
        <p style={{ margin: "0 0 8px" }}>
          “{r.review}”
          {r.review_status === "pending" && (
            <span className="muted"> · {t("rest.rev.pending")}</span>
          )}
        </p>
      ) : null}
      {r.reply && !writing && (
        <div className="note">
          <strong>{t("rest.rev.yourReply")}</strong> {r.reply}
        </div>
      )}
      {r.review && r.review_status !== "hidden" && !writing && (
        <button className="btn btn-small" onClick={() => setWriting(true)}>
          {r.reply ? t("rest.rev.edit") : t("rest.rev.reply")}
        </button>
      )}
      {writing && (
        <div className="field">
          <label htmlFor={`reply-${r.order_id}`}>
            {t("rest.rev.replyLabel")}
          </label>
          <textarea
            id={`reply-${r.order_id}`}
            rows={3}
            maxLength={500}
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder={t("rest.rev.replyHint")}
            style={{
              borderRadius: 10,
              border: "1px solid var(--line)",
              padding: 10,
            }}
          />
          <div className="row-actions">
            <button
              className="btn btn-primary"
              disabled={!text.trim() || reply.isPending}
              onClick={() => reply.mutate()}
            >
              {t("rest.rev.post")}
            </button>
            <button className="btn" onClick={() => setWriting(false)}>
              {t("common.cancel")}
            </button>
          </div>
        </div>
      )}
      {reply.isError && (
        <p className="error">
          {reply.error.message === "reply_flagged"
            ? t("rest.rev.flagged")
            : t("common.error")}
        </p>
      )}
    </section>
  );
}
