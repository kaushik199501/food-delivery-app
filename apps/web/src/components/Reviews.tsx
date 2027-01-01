"use client";

import type { Restaurant, Reviews as ReviewsPage } from "@fd/api-client";
import { tagKey } from "@fd/customer-core/rating";
import { useInfiniteQuery } from "@tanstack/react-query";
import Link from "next/link";

import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import { restaurantPath } from "@/lib/urls";

import { Button, Retry, Spinner } from "./ui";

const PAGE = 20;

/** A restaurant's rating and what customers wrote, newest first. */
export function Reviews({ restaurant: r, initial }: { restaurant: Restaurant; initial: ReviewsPage | null }) {
  const { t, date } = useI18n();
  const { api } = useSession();
  const q = useInfiniteQuery({
    queryKey: ["reviews", r.id],
    initialPageParam: 0,
    initialData: initial ? { pages: [initial], pageParams: [0] } : undefined,
    staleTime: 60_000,
    queryFn: async ({ pageParam }) => {
      const { data } = await api.orders.GET("/v1/restaurants/{restaurantID}/reviews", { params: { path: { restaurantID: r.id }, query: { limit: PAGE, offset: pageParam } } });
      if (!data) throw new Error("reviews");
      return data;
    },
    getNextPageParam: (last, all) => (last.has_more ? all.length * PAGE : undefined),
  });
  const s = q.data?.pages[0]?.summary;
  return (
    <div className="wrap narrow page stack-lg">
      <div>
        <Link href={restaurantPath(r)}>{r.name}</Link>
        <h1>{t("reviews.title")}</h1>
      </div>
      {q.isError ? <Retry onRetry={() => void q.refetch()} /> : !s ? <Spinner /> : null}
      {s && s.rating_count > 0 ? (
        <div className="row" style={{ gap: 32 }}>
          <div>
            <strong style={{ font: "800 3rem/1 var(--display)" }}>{s.rating.toFixed(1)} ★</strong>
            <p className="muted">{t("reviews.count", { count: s.rating_count })}</p>
          </div>
          <ul className="grow stack" style={{ gap: 4, minWidth: 200 }}>
            {[5, 4, 3, 2, 1].map((n) => {
              const c = s.stars[n - 1] ?? 0;
              return (
                <li key={n} className="row" style={{ flexWrap: "nowrap" }}>
                  <span className="sr">{t("reviews.bar", { stars: n, count: c })}</span>
                  <span aria-hidden="true">{n} ★</span>
                  <span className="bar grow" aria-hidden="true">
                    <i style={{ width: `${Math.round((c / s.rating_count) * 100)}%` }} />
                  </span>
                </li>
              );
            })}
          </ul>
        </div>
      ) : s ? (
        <p className="muted">{t("reviews.none")}</p>
      ) : null}
      <ul className="rows">
        {q.data?.pages
          .flatMap((p) => p.reviews)
          .map((v, i) => (
            <li key={`${v.at}-${i}`} className="stack" style={{ gap: 6, paddingBlock: 18 }}>
              <p className="facts">
                <span className="rating" style={v.food_stars < 3 ? { background: "var(--chilli)" } : v.food_stars === 3 ? { background: "#8a5a00" } : undefined}>
                  {v.food_stars} ★
                </span>
                <span className="muted">{date(v.at, { day: "numeric", month: "short", year: "numeric" })}</span>
              </p>
              {v.review ? <p>{v.review}</p> : null}
              {v.food_tags.length ? <p className="muted">{v.food_tags.map((x) => t(tagKey(x))).join(", ")}</p> : null}
              {v.reply ? (
                <div className="notice">
                  <strong>{t("reviews.restaurantReplied")}</strong>
                  <p>{v.reply}</p>
                </div>
              ) : null}
            </li>
          ))}
      </ul>
      {q.hasNextPage ? (
        <Button kind="plain" busy={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {t("web.showMore")}
        </Button>
      ) : null}
    </div>
  );
}
