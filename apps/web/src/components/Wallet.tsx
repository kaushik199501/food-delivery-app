"use client";

import { useInfiniteQuery } from "@tanstack/react-query";
import Link from "next/link";

import { useI18n } from "@/lib/i18n";
import { mine, useSession } from "@/lib/session";

import { Account } from "./Account";
import { Button, Retry, Spinner } from "./ui";

export function Wallet() {
  const { t } = useI18n();
  return (
    <Account title={t("wallet.title")}>
      <History />
    </Account>
  );
}

/** The balance, then every line that made it. */
function History() {
  const { t, money, date } = useI18n();
  const { api } = useSession();
  const wallet = useInfiniteQuery({
    queryKey: ["wallet", "history"],
    meta: mine,
    initialPageParam: undefined as number | undefined,
    queryFn: async ({ pageParam }) => {
      const { data } = await api.orders.GET("/v1/wallet", { params: { query: pageParam ? { before: pageParam } : {} } });
      if (!data) throw new Error("wallet");
      return data;
    },
    getNextPageParam: (last) => (last.txns.length === 30 ? last.txns.at(-1)?.id : undefined),
  });
  if (wallet.isError && !wallet.data) return <Retry onRetry={() => void wallet.refetch()} />;
  if (!wallet.data) return <Spinner />;
  const txns = wallet.data.pages.flatMap((p) => p.txns);
  return (
    <>
      <div className="panel">
        <span>{t("wallet.balance")}</span>
        <strong style={{ font: "800 2.4rem/1 var(--display)" }}>{money(wallet.data.pages[0]?.balance_paise ?? 0)}</strong>
        <p>
          <Link href="/gift">{t("giftcard.have")}</Link>
        </p>
      </div>
      {txns.length ? (
        <ul className="rows">
          {txns.map((x) => (
            <li key={x.id} className="between" style={{ paddingBlock: 12 }}>
              <div>
                <h3>{t(`wallet.kind.${x.kind}`)}</h3>
                <p className="muted">
                  {x.note ? `${x.note}. ` : ""}
                  {date(x.at, { day: "numeric", month: "short", hour: "numeric", minute: "2-digit" })}
                </p>
              </div>
              <strong className={x.amount_paise > 0 ? "good" : undefined}>
                {x.amount_paise > 0 ? "+" : "−"}
                {money(Math.abs(x.amount_paise))}
              </strong>
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">{t("wallet.empty")}</p>
      )}
      {wallet.hasNextPage ? (
        <Button kind="plain" busy={wallet.isFetchingNextPage} onClick={() => void wallet.fetchNextPage()}>
          {t("web.showMore")}
        </Button>
      ) : null}
    </>
  );
}
