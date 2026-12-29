"use client";

import type { Group, GroupPerson } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { isLiveGroup } from "@fd/customer-core/group";
import { isOpenStatus, slotText, statusKey } from "@fd/customer-core/orderKinds";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { useCart, useCartView } from "@/lib/cart";
import { useGroup, useGroupActions, useGroupLive, useGroupProblem, useMyName } from "@/lib/group";
import { useI18n } from "@/lib/i18n";
import type { ApiFailure } from "@/lib/place";
import { useShare } from "@/lib/share";

import { CartLines } from "./CartLines";
import { NeedLogin } from "./NeedLogin";
import { Button, Dialog, Field, Retry, Spinner, VegMark } from "./ui";

/** A shared cart: join it, see who picked what, and for the host, lock it and pay. */
export function GroupView({ code }: { code: string }) {
  const { t } = useI18n();
  return (
    <NeedLogin title={t("group.haveLink")}>
      <Loaded code={code} />
    </NeedLogin>
  );
}

function Loaded({ code }: { code: string }) {
  const { t } = useI18n();
  const group = useGroup(code);
  const inCart = useCart((s) => s.group);
  useGroupLive(inCart === code ? undefined : code); // the cart's own group is followed already
  const g = group.data;
  if (!g) {
    if (group.isPending) return <Spinner />;
    if ((group.error as ApiFailure).body?.error?.code === "group_not_found") return <p className="wrap page">{t("group.gone")}</p>;
    return <Retry onRetry={() => void group.refetch()} />;
  }
  if (g.status === "cancelled" || g.status === "expired" || (!g.joined && g.status === "ordered")) return <Over g={g} />;
  if (!g.joined) return <Invitation g={g} />;
  return g.order ? <Ordered g={g} order={g.order} /> : <Together g={g} />;
}

function Over({ g }: { g: Group }) {
  const { t } = useI18n();
  return (
    <div className="wrap page stack">
      <h1>{t("group.title")}</h1>
      <p>{t(g.status === "cancelled" ? "group.cancelled" : "group.gone")}</p>
      <div>
        <Link className="btn" href={`/restaurant/${g.restaurant_id}`}>
          {g.restaurant_name}
        </Link>
      </div>
    </div>
  );
}

function Invitation({ g }: { g: Group }) {
  const { t } = useI18n();
  const mine = useMyName().data;
  const cart = useCartView();
  const router = useRouter();
  const act = useGroupActions(g.code);
  const [typed, setName] = useState<string | null>(null);
  const [tried, setTried] = useState(false);
  const name = typed ?? mine ?? "";
  if (g.status === "locked") return <p className="wrap page">{t("group.locked")}</p>;
  return (
    <form
      className="wrap page stack"
      style={{ maxWidth: 560 }}
      onSubmit={(e) => {
        e.preventDefault();
        setTried(true);
        // A callback given to mutate() is dropped once joining swaps this form for the group.
        if (name.trim()) act.mutateAsync({ do: "join", name }).then(() => router.push(`/restaurant/${g.restaurant_id}`), () => undefined);
      }}
    >
      <h1>{t("group.inviteTitle", { name: g.host_name, restaurant: g.restaurant_name })}</h1>
      <p>{t("group.inviteBody", { name: g.host_name })}</p>
      <Field
        label={t("group.yourName")}
        value={name}
        maxLength={40}
        autoComplete="given-name"
        error={tried && !name.trim() ? t("group.nameNeeded") : null}
        onChange={(e) => setName(e.target.value)}
      />
      {cart.items.length ? <p className="notice">{t("group.joinReplaces")}</p> : null}
      <Problem error={act.error} />
      <div>
        <Button type="submit" busy={act.isPending}>
          {t("group.join")}
        </Button>
      </div>
    </form>
  );
}

function Problem({ error }: { error: Error | null }) {
  const { t } = useI18n();
  return error ? (
    <p className="bad" role="alert">
      {t(errorKey((error as ApiFailure).body))}
    </p>
  ) : null;
}

function Together({ g }: { g: Group }) {
  const { t, money } = useI18n();
  const router = useRouter();
  const act = useGroupActions(g.code);
  const refused = useGroupProblem((s) => s.error);
  const { share, copied } = useShare();
  const [asking, setAsking] = useState(false);
  const me = g.people.find((p) => p.is_me)!;
  const open = g.status === "open";
  const waiting = g.people.filter((p) => !p.done && !p.is_me);
  const cancelOrLeave = () => {
    setAsking(false);
    act.mutate(g.is_host ? { do: "cancel" } : { do: "leave", person: me.id });
  };
  return (
    <div className="wrap page">
      <h1>{t("group.title")}</h1>
      <p style={{ marginBottom: 20 }}>
        <Link href={`/restaurant/${g.restaurant_id}`}>{g.restaurant_name}</Link>
      </p>
      <div className="split">
        <div className="stack-lg">
          {open ? null : (
            <p className="notice" role="status">
              {g.is_host ? t("group.lockHint") : t("group.hostPaying", { name: g.host_name })}
            </p>
          )}
          {refused ? (
            <p className="notice bad-box" role="alert">
              {t(errorKey(refused))}
            </p>
          ) : null}
          <section className="stack">
            <h2>{t("group.you", { name: me.name })}</h2>
            {open ? <MyDishes /> : <Dishes p={me} />}
            {open ? (
              <div className="row">
                <Link className="btn plain" href={`/restaurant/${g.restaurant_id}`}>
                  {t("group.addDishes")}
                </Link>
                {g.is_host ? null : (
                  <Button kind={me.done ? "plain" : "main"} onClick={() => act.mutate({ do: "done", done: !me.done })}>
                    {t(me.done ? "group.notDone" : "group.done")}
                  </Button>
                )}
              </div>
            ) : null}
            {me.done && open && !g.is_host ? <p role="status">{t("group.hostWaiting", { name: g.host_name })}</p> : null}
          </section>
          {g.people
            .filter((p) => !p.is_me)
            .map((p) => (
              <section key={p.id} className="stack" style={{ gap: 8 }}>
                <div className="between">
                  <h2>{p.name}</h2>
                  <span className={p.done || p.is_host ? "good strong" : "muted"}>{t(p.is_host ? "group.host" : p.done ? "group.ready" : "group.choosing")}</span>
                </div>
                <Dishes p={p} />
                {g.is_host ? (
                  <div>
                    <Button kind="link" onClick={() => act.mutate({ do: "leave", person: p.id })}>
                      {t("group.remove", { name: p.name })}
                    </Button>
                  </div>
                ) : null}
              </section>
            ))}
        </div>
        <aside className="sticky stack">
          {open ? (
            <div className="panel">
              {g.is_host ? <p>{t("group.startHint")}</p> : null}
              <div className="row">
                <Button kind={g.is_host && g.people.length > 1 ? "plain" : "main"} onClick={() => void share(t("group.shareText", { restaurant: g.restaurant_name, url: g.url }))}>
                  {t("group.share")}
                </Button>
                <span role="status">{copied ? t("gift.copied") : ""}</span>
              </div>
            </div>
          ) : null}
          <div className="panel">
            <div className="between strong">
              <span>{t("cart.itemTotal")}</span>
              <span>{money(g.items_total_paise)}</span>
            </div>
            {g.is_host && open && waiting.length ? <p className="muted">{t("group.waitingFor", { names: waiting.map((p) => p.name).join(", ") })}</p> : null}
            {g.is_host ? (
              open ? (
                <>
                  <Button
                    wide
                    busy={act.isPending && act.variables?.do === "lock"}
                    disabled={!g.items_total_paise}
                    onClick={() => act.mutate({ do: "lock", locked: true }, { onSuccess: () => router.push(`/g/${g.code}/pay`) })}
                  >
                    {t("group.lock")}
                  </Button>
                  <p className="muted small">{t("group.lockHint")}</p>
                </>
              ) : (
                <>
                  <Link className="btn wide" href={`/g/${g.code}/pay`}>
                    {t("group.toPayment")}
                  </Link>
                  <Button kind="link" onClick={() => act.mutate({ do: "lock", locked: false })}>
                    {t("group.reopen")}
                  </Button>
                </>
              )
            ) : null}
          </div>
          <Problem error={act.error} />
          {g.is_host || open ? (
            <div>
              <Button kind="link" onClick={() => setAsking(true)}>
                {t(g.is_host ? "group.cancel" : "group.leave")}
              </Button>
            </div>
          ) : null}
        </aside>
      </div>
      {asking ? (
        <Dialog
          title={t(g.is_host ? "group.cancel" : "group.leave")}
          onClose={() => setAsking(false)}
          foot={
            <>
              <Button kind="plain" onClick={() => setAsking(false)}>
                {t("common.back")}
              </Button>
              <Button onClick={cancelOrLeave}>{t(g.is_host ? "group.cancel" : "group.leave")}</Button>
            </>
          }
        />
      ) : null}
    </div>
  );
}

/** My own dishes change right here; the server follows. */
function MyDishes() {
  const { t } = useI18n();
  const cart = useCartView();
  return cart.items.length ? <CartLines /> : <p className="muted">{t("group.nothing")}</p>;
}

function Dishes({ p }: { p: GroupPerson }) {
  const { t, money } = useI18n();
  if (!p.lines.length) return <p className="muted">{t("group.nothing")}</p>;
  return (
    <ul className="stack" style={{ gap: 6 }}>
      {p.lines.map((l, n) => (
        <li key={n} className="between">
          <span>
            <VegMark veg={l.is_veg} /> {l.quantity} × {l.name}
            {l.options ? <span className="muted small"> {l.options.split(" · ").join(", ")}</span> : null}
          </span>
          <span>{money(l.unit_price_paise * l.quantity)}</span>
        </li>
      ))}
    </ul>
  );
}

function Ordered({ g, order: o }: { g: Group; order: NonNullable<Group["order"]> }) {
  const { t, money, date, locale } = useI18n();
  const open = isOpenStatus(o.status);
  const paying = o.status === "awaiting_payment" && !g.is_host;
  return (
    <div className="wrap page stack-lg" style={{ maxWidth: 720 }}>
      <div>
        <p className="muted">
          {t("group.title")}, {g.restaurant_name}
        </p>
        <h1 aria-live="polite">{paying ? t("group.hostPaying", { name: g.host_name }) : t(statusKey(o.status, o.fulfilment))}</h1>
        {open && o.scheduled_for ? (
          <p className="strong">{slotText(t, locale, o.scheduled_for)}</p>
        ) : open && o.arrive_by && o.status !== "awaiting_payment" ? (
          <p className="strong">{t(o.fulfilment === "pickup" ? "how.readyBy" : "order.arriveBy", { time: date(o.arrive_by, { hour: "numeric", minute: "2-digit" }) })}</p>
        ) : null}
        {o.id ? (
          <p style={{ marginTop: 12 }}>
            <Link className="btn" href={`/orders/${o.id}`}>
              {t("group.openOrder")}
            </Link>
          </p>
        ) : null}
      </div>
      <section className="stack">
        <h2>{t("group.split")}</h2>
        {g.people
          .filter((p) => p.lines.length)
          .map((p) => (
            <div key={p.id} className="panel">
              <div className="between strong">
                <span>{p.is_me ? t("group.you", { name: p.name }) : p.name}</span>
                <span>{money(p.share_paise ?? p.items_paise)}</span>
              </div>
              <Dishes p={p} />
            </div>
          ))}
        <div className="between strong">
          <span>{t("cart.toPay")}</span>
          <span>{money(o.total_paise)}</span>
        </div>
        <p className="muted small">{t("group.splitHint")}</p>
      </section>
    </div>
  );
}

/** On the menu: which group these dishes are for, and the way back to it. */
export function GroupNotice({ restaurantId }: { restaurantId: string }) {
  const { t } = useI18n();
  const cart = useCartView();
  const g = useGroup(cart.group).data;
  const refused = useGroupProblem((s) => s.error);
  if (!g || g.restaurant_id !== restaurantId || !isLiveGroup(g)) return null;
  return (
    <div className="notice" role="status" style={{ marginTop: 20 }}>
      <strong>{g.is_host ? t("group.title") : t("group.bar", { name: g.host_name })}</strong>
      {refused || g.status === "locked" ? <p className="bad">{t(refused ? errorKey(refused) : "group.locked")}</p> : null}
      <p>
        <Link href={`/g/${g.code}`}>{t("group.see")}</Link>
      </p>
    </div>
  );
}
