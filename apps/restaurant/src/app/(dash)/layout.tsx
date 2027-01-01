"use client";

import { formatOpensAt, type MessageKey } from "@fd/i18n";
import { useMutation, useQueries, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, type ReactNode } from "react";

import { BusyControl } from "@/components/BusyControl";
import { LanguagePicker } from "@/components/LanguagePicker";
import { isManager, isOwner, PAGE_ACCESS, restaurantIds } from "@/lib/board";
import { useI18n } from "@/lib/i18n";
import { opsBanner } from "@/lib/ops";
import { RestaurantProvider, type Outlet } from "@/lib/restaurant";
import { fetchRestaurantPage } from "@/lib/restaurantPage";
import { useSession } from "@/lib/session";
import { setStored, useStored } from "@/lib/stored";
import { useOps } from "@/lib/useOps";

const PICK_KEY = "fd.restaurant";

const TABS: [string, MessageKey][] = [
  ["/", "rest.tab.orders"],
  ["/parties", "party.title"],
  ["/menu", "rest.tab.menu"],
  ["/hours", "rest.tab.hours"],
  ["/reviews", "rest.tab.reviews"],
  ["/complaints", "rest.tab.complaints"],
  ["/sales", "rest.tab.sales"],
  ["/insights", "rest.tab.insights"],
  ["/offers", "rest.tab.offers"],
  ["/ads", "rest.tab.ads"],
  ["/payouts", "rest.tab.payouts"],
  ["/team", "rest.tab.team"],
  ["/pos", "rest.tab.pos"],
];

function allowed(o: Outlet, path: string): boolean {
  const need = PAGE_ACCESS[path];
  return !need || (need === "owner" ? o.isOwner : o.isManager);
}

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

  // One small cached read per outlet this login works at (usually one).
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

  const outlets: Outlet[] = ids.map((id, i) => ({
    id,
    name: pages[i]?.data?.restaurant.name ?? "",
    isOwner: isOwner(roles, id),
    isManager: isManager(roles, id),
  }));
  const here = outlets[ids.indexOf(current)]!;

  return (
    <RestaurantProvider value={{ ...here, outlets }}>
      <header className="topbar">
        {ids.length === 1 ? (
          <span className="name">{page?.restaurant.name ?? "…"}</span>
        ) : (
          <select
            className="name"
            aria-label={t("rest.pick")}
            value={current}
            onChange={(e) => {
              setStored(PICK_KEY, e.target.value);
            }}
            style={{ minHeight: 44, borderRadius: 8, maxWidth: "100%" }}
          >
            {ids.map((id, i) => (
              <option key={id} value={id}>
                {pages[i]?.data?.restaurant.name ?? id.slice(0, 8)}
              </option>
            ))}
          </select>
        )}
        <nav className="tabs">
          {TABS.filter(([href]) => allowed(here, href)).map(([href, label]) => (
            <Link key={href} href={href} aria-current={path === href ? "page" : undefined}>
              {t(label)}
            </Link>
          ))}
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
      {allowed(here, path) ? (
        children
      ) : (
        <main className="page">
          <h1 style={{ marginTop: 0 }}>{t("rest.noAccess.title")}</h1>
          <p className="muted">{t(PAGE_ACCESS[path] === "owner" ? "rest.noAccess.owner" : "rest.noAccess.manager")}</p>
          <Link className="btn" href="/">
            {t("rest.tab.orders")}
          </Link>
        </main>
      )}
    </RestaurantProvider>
  );
}
