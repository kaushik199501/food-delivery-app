"use client";

import { isOpenStatus, slotText, statusKey } from "@fd/customer-core/orderKinds";
import { useInfiniteQuery } from "@tanstack/react-query";
import Link from "next/link";

import { useI18n } from "@/lib/i18n";
import { mine, useSession } from "@/lib/session";

import { Account } from "./Account";
import { Button, Retry, Spinner } from "./ui";

/** Order history, newest first, 20 at a time. */
export function Orders() {
  const { t } = useI18n();
  return (
    <Account title={t("home.yourOrders")}>
      <List />
    </Account>
  );
}

function List() {
  const { t, money, date, locale } = useI18n();
  const { api } = useSession();
  const orders = useInfiniteQuery({
    queryKey: ["orders"],
    meta: mine,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data } = await api.orders.GET("/v1/orders", { params: { query: pageParam ? { before: pageParam } : {} } });
      if (!data) throw new Error("orders");
      return data.orders;
    },
    getNextPageParam: (last) => (last.length === 20 ? last.at(-1)?.placed_at : undefined),
  });
  const list = orders.data?.pages.flat();
  if (orders.isError && !list) return <Retry onRetry={() => void orders.refetch()} />;
  if (!list) return <Spinner />;
  if (!list.length) {
    return (
      <>
        <p className="muted">{t("order.empty")}</p>
        <div>
          <Link className="btn" href="/">
            {t("order.backHome")}
          </Link>
        </div>
      </>
    );
  }
  return (
    <>
      <ul className="rows">
        {list.map((o) => (
          <li key={o.id}>
            <Link className="row-link" href={`/orders/${o.id}`}>
              <h3>{o.restaurant_name}</h3>
              <span>{money(o.bill.total_paise)}</span>
              <span className="muted clip">{o.items.map((i) => `${i.quantity} × ${i.name}`).join(", ")}</span>
              <span className="muted">{date(o.placed_at, { day: "numeric", month: "short", hour: "numeric", minute: "2-digit" })}</span>
              <span className={isOpenStatus(o.status) ? "good strong" : "muted"}>
                {t(statusKey(o.status, o.fulfilment))}
                {o.status === "scheduled" && o.scheduled_for ? `. ${slotText(t, locale, o.scheduled_for)}` : ""}
              </span>
            </Link>
          </li>
        ))}
      </ul>
      {orders.hasNextPage ? (
        <Button kind="plain" busy={orders.isFetchingNextPage} onClick={() => void orders.fetchNextPage()}>
          {t("order.loadMore")}
        </Button>
      ) : null}
    </>
  );
}
