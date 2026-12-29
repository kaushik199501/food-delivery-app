"use client";

import { formatOpensAt } from "@fd/i18n";
import { useMutation, useQueries, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, type ReactNode } from "react";

import { BusyControl } from "@/components/BusyControl";
import { LanguagePicker } from "@/components/LanguagePicker";
import { isOwner, restaurantIds } from "@/lib/board";
import { useI18n } from "@/lib/i18n";
import { opsBanner } from "@/lib/ops";
import { RestaurantProvider } from "@/lib/restaurant";
import { fetchRestaurantPage } from "@/lib/restaurantPage";
import { useSession } from "@/lib/session";
import { setStored, useStored } from "@/lib/stored";
import { useOps } from "@/lib/useOps";

const PICK_KEY = "fd.restaurant";

export default function DashLayout({ children }: { children: ReactNode }) {
  const { api, session, tokens, ready } = useSession();
  const { t, locale } = useI18n();
  const router = useRouter();
  const path = usePathname();
  const qc = useQueryClient();

  useEffect(() => {
    if (ready && !tokens) router.replace("/login");
  }, [ready, tokens, router]);

  const roles = tokens?.user.roles ?? [];
  const ids = restaurantIds(roles);
  // New partners still signing up go to their application.
  const applicant = ids.length === 0 && roles.some((r) => r.name === "restaurant_applicant");
  useEffect(() => {
    if (applicant) router.replace("/onboarding");
  }, [applicant, router]);
  const picked = useStored(PICK_KEY);
  const current = ids.includes(picked ?? "") ? (picked as string) : ids[0];

  // One small read per restaurant the user works for (almost always one).
  const pages = useQueries({
    queries: ids.map((id) => ({
      queryKey: ["restaurant", id],
      queryFn: () => fetchRestaurantPage(api, id),
    })),
  });
  const page = pages[ids.indexOf(current ?? "")]?.data;
  const accepting = page?.restaurant.is_accepting_orders ?? true;
  const ops = useOps(current);
  const missed = opsBanner(ops.data, accepting);

  const toggle = useMutation({
    mutationFn: async (next: boolean) => {
      const { error } = await api.catalog.PUT("/v1/restaurants/{id}/accepting-orders", {
        params: { path: { id: current as string } },
        body: { accepting: next },
      });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async (next) => {
      const key = ["restaurant", current];
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData(key);
      qc.setQueryData(key, (old: typeof page) => (old ? { ...old, restaurant: { ...old.restaurant, is_accepting_orders: next } } : old));
      return { before };
    },
    onError: (_e, _v, c) => qc.setQueryData(["restaurant", current], c?.before),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["restaurant", current] });
      void qc.invalidateQueries({ queryKey: ["ops", current] });
    },
  });

  if (!ready || !tokens || applicant) return <p className="page muted">{t("common.wait")}</p>;
  if (!current) {
    return (
      <main className="login">
        <h1>{t("rest.noRestaurant.title")}</h1>
        <p>{t("rest.noRestaurant.body")}</p>
        <button className="btn" onClick={() => void session.logout()}>
          {t("rest.logout")}
        </button>
      </main>
    );
  }

  return (
    <RestaurantProvider value={{ id: current, name: page?.restaurant.name ?? "", isOwner: isOwner(roles, current) }}>
      <header className="topbar">
        <span className="name">{page?.restaurant.name ?? "…"}</span>
        {ids.length > 1 && (
          <select
            aria-label={t("rest.pick")}
            value={current}
            onChange={(e) => {
              setStored(PICK_KEY, e.target.value);
            }}
            style={{ minHeight: 36, borderRadius: 8 }}
          >
            {ids.map((id, i) => (
              <option key={id} value={id}>
                {pages[i]?.data?.restaurant.name ?? id.slice(0, 8)}
              </option>
            ))}
          </select>
        )}
        <nav className="tabs">
          <Link href="/" aria-current={path === "/" ? "page" : undefined}>
            {t("rest.tab.orders")}
          </Link>
          <Link href="/parties" aria-current={path === "/parties" ? "page" : undefined}>
            {t("party.title")}
          </Link>
          <Link href="/menu" aria-current={path === "/menu" ? "page" : undefined}>
            {t("rest.tab.menu")}
          </Link>
          <Link href="/hours" aria-current={path === "/hours" ? "page" : undefined}>
            {t("rest.tab.hours")}
          </Link>
          <Link href="/reviews" aria-current={path === "/reviews" ? "page" : undefined}>
            {t("rest.tab.reviews")}
          </Link>
          <Link href="/complaints" aria-current={path === "/complaints" ? "page" : undefined}>
            {t("rest.tab.complaints")}
          </Link>
          {isOwner(roles, current) && (
            <Link href="/sales" aria-current={path === "/sales" ? "page" : undefined}>
              {t("rest.tab.sales")}
            </Link>
          )}
          {isOwner(roles, current) && (
            <Link href="/payouts" aria-current={path === "/payouts" ? "page" : undefined}>
              {t("rest.tab.payouts")}
            </Link>
          )}
        </nav>
        <button
          className="switch"
          role="switch"
          aria-checked={accepting}
          onClick={() => toggle.mutate(!accepting)}
          disabled={!page || toggle.isPending}
          style={{ background: "none", border: 0 }}
        >
          <span className="track" />
          {accepting ? t("rest.open") : t("rest.paused")}
        </button>
        {accepting && <BusyControl id={current} page={page} />}
        <LanguagePicker />
        <button className="btn btn-small" onClick={() => void session.logout().then(() => router.replace("/login"))}>
          {t("rest.logout")}
        </button>
      </header>
      {missed?.kind === "paused" ? (
        <div className="banner banner-off" role="alert">
          {t("rest.ops.paused", { count: missed.misses })}
        </div>
      ) : (
        !accepting && <div className="banner banner-off">{t("rest.pausedBanner")}</div>
      )}
      {missed?.kind === "warn" && (
        <div className="banner banner-warn" role="status">
          {missed.pauseAfter > 0
            ? t("rest.ops.warn", { count: missed.misses, pause: missed.pauseAfter })
            : t("rest.ops.warnNoPause", { count: missed.misses })}
        </div>
      )}
      {accepting && page && !page.open.open_now && (
        <div className="banner banner-off">
          {t("rest.outsideHours")}
          {page.open.opens_at ? ` ${formatOpensAt(locale, page.open.opens_at)}.` : ""}{" "}
          <Link href="/hours">{t("rest.hours.title")}</Link>
        </div>
      )}
      {accepting && page?.restaurant.busy_minutes && page.restaurant.busy_until ? (
        <div className="banner banner-busy" role="status">
          {t("rest.busy.banner", {
            minutes: page.restaurant.busy_minutes,
            time: new Intl.DateTimeFormat(`${locale}-IN`, { hour: "numeric", minute: "2-digit" }).format(new Date(page.restaurant.busy_until)),
          })}
        </div>
      ) : null}
      {toggle.isError && <div className="banner banner-warn">{t("common.error")}</div>}
      {children}
    </RestaurantProvider>
  );
}
