"use client";

import type { Fulfilment, Group, Quote } from "@fd/api-client";
import { labelOf } from "@fd/customer-core/addresses";
import { cartRules } from "@fd/customer-core/cart";
import { delayTexts } from "@fd/customer-core/delays";
import { errorKey } from "@fd/customer-core/errors";
import { couponSaving } from "@fd/customer-core/member";
import { offerText, problemKey } from "@fd/customer-core/offers";
import { directionsUrl, EMPTY_GIFT, type GiftForm, giftProblems, slotText, toReceiver } from "@fd/customer-core/orderKinds";
import { type PayChoice, walletCovers } from "@fd/customer-core/payments";
import { distanceM } from "@fd/customer-core/tracking";
import type { MessageKey } from "@fd/i18n/format";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";

import { useCart, useCartReady, useCartView } from "@/lib/cart";
import { useGroup } from "@/lib/group";
import { useI18n } from "@/lib/i18n";
import { goPay, newKey } from "@/lib/payments";
import { type ApiFailure, fail, useAddresses, usePlace } from "@/lib/place";
import { mine, useSession } from "@/lib/session";
import { loginPath } from "@/lib/urls";

import { AddressForm } from "./AddressForm";
import { BillDetails } from "./BillDetails";
import { CartLines } from "./CartLines";
import { GiftFields } from "./GiftFields";
import { NeedLogin } from "./NeedLogin";
import { SlotPicker } from "./SlotPicker";
import { StartGroup } from "./StartGroup";
import { Button, Dialog, Field, RadioChip, Spinner, VegMark } from "./ui";

const TIPS = [0, 2000, 3000, 5000];

/** Cart and checkout on one page: items, delivery or pickup, time, address, tip, note, payment, bill, one button. */
export function Checkout() {
  const group = useCartView().group;
  const router = useRouter();
  useEffect(() => {
    if (group) router.replace(`/g/${group}`); // your dishes are part of a shared cart
  }, [group, router]);
  return group ? <Spinner /> : <Form />;
}

/** The host paying for a locked group order. */
export function GroupCheckout({ code }: { code: string }) {
  const { t } = useI18n();
  return (
    <NeedLogin title={t("group.title")}>
      <GroupForm code={code} />
    </NeedLogin>
  );
}

function GroupForm({ code }: { code: string }) {
  const router = useRouter();
  const [group, setGroup] = useState<Group | null>(null);
  const g = useGroup(code);
  if (!group && g.data?.is_host && g.data.status === "locked") setGroup(g.data); // kept, so ordering doesn't pull the page away
  const wrong = !group && (g.isError || !!g.data);
  useEffect(() => {
    if (wrong) router.replace(`/g/${code}`);
  }, [wrong, code, router]);
  return group ? <Form group={group} /> : <Spinner />;
}

function Form({ group }: { group?: Group }) {
  const { t, locale, money, distance } = useI18n();
  const { api, ready, signedIn } = useSession();
  const router = useRouter();
  const qc = useQueryClient();
  const own = useCartView();
  const cart = group ? { restaurant: { id: group.restaurant_id, name: group.restaurant_name }, items: [] } : own;
  const cartReady = useCartReady();
  const { place, setPicking, chooseAddress } = usePlace();
  const addresses = useAddresses();
  const saved = place.address;

  const [note, setNote] = useState("");
  const [tip, setTip] = useState(0);
  const [payment, setPayment] = useState<PayChoice>("online");
  const [coupon, setCoupon] = useState("");
  const [fulfilment, setFulfilment] = useState<Fulfilment>("delivery");
  const [slot, setSlot] = useState<string | null>(null); // null = as soon as possible
  const [gift, setGift] = useState<GiftForm | null>(null);
  const [checkGift, setCheckGift] = useState(false);
  const [open, setOpen] = useState<"offers" | "address" | "edit" | "time" | null>(null);
  const [placing, setPlacing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // One key per visit to this page: a retry after a network blip can't order twice.
  const [idempotencyKey] = useState(newKey);

  const changeGift = (g: GiftForm | null) => {
    setGift(g);
    setError(null);
  };
  const pickup = fulfilment === "pickup";
  const to = pickup ? null : gift; // orders for someone else are delivered
  const lines = cartRules.toLines(cart);
  const body = {
    restaurant_id: cart.restaurant?.id ?? "",
    lines,
    ...(group ? { group_code: group.code } : {}),
    address: { text: saved?.text ?? place.label, lat: place.lat, lng: place.lng },
    fulfilment,
    ...(slot ? { scheduled_for: slot } : {}),
    tip_paise: pickup ? 0 : tip,
    ...(coupon ? { coupon_code: coupon } : {}),
  };
  const quote = useQuery({
    queryKey: ["quote", body],
    meta: mine,
    enabled: signedIn && (lines.length > 0 || !!group) && !addresses.isLoading,
    placeholderData: (prev) => prev, // keep the old bill on screen while quantities change
    queryFn: async (): Promise<Quote> => {
      const { data, error: e } = await api.orders.POST("/v1/orders/quote", { body });
      if (e) fail(e);
      return data;
    },
  });
  // Gentle reminders about the chosen address (never blocks the order).
  const check = useQuery({
    queryKey: ["address-check", saved],
    meta: mine,
    enabled: !!saved,
    staleTime: Infinity,
    queryFn: async () => {
      const { label, label_note, house, area, landmark, lat, lng } = saved!;
      return (await api.identity.POST("/v1/me/addresses/check", { body: { label, label_note, house, area, landmark, lat, lng } })).data ?? null;
    },
  });

  // Where to collect: only asked for when someone picks pickup.
  const counter = useQuery({
    queryKey: ["restaurant", cart.restaurant?.id],
    enabled: pickup && !!cart.restaurant,
    staleTime: 60_000,
    queryFn: async () => {
      const { data, error: e } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id: cart.restaurant!.id } } });
      if (e) fail(e);
      return data;
    },
  }).data?.restaurant;

  if (!cartReady) return <Spinner />;
  if (!cart.restaurant || (!cart.items.length && !group)) {
    if (placing) return <Placing />;
    return (
      <div className="wrap page stack">
        <h1>{t("cart.empty")}</h1>
        <div>
          <Link className="btn" href="/">
            {t("order.backHome")}
          </Link>
        </div>
      </div>
    );
  }

  const q = quote.data;
  const bill = q?.bill;
  const applied = q?.coupon?.applied ? q.coupon : undefined;
  const problem = q?.coupon && !q.coupon.applied ? q.coupon : undefined;
  const best = q?.offers.find((o) => o.usable);
  const canWallet = walletCovers(q?.wallet_balance_paise, bill?.total_paise);
  const prepay = pickup || !!to?.hideBill;
  const method: PayChoice = (payment === "wallet" && !canWallet) || (payment === "cod" && prepay) ? "online" : payment;
  const quoteCode = quote.isError ? (quote.error as ApiFailure).body?.error?.code : undefined;

  async function placeOrder() {
    if (!saved && !pickup) {
      setError(t("cart.addressNeeded"));
      return;
    }
    const wrong = to ? Object.values(giftProblems(to))[0] : undefined;
    if (wrong) {
      setCheckGift(true);
      setError(t(wrong));
      return;
    }
    setPlacing(true);
    setError(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/orders", {
        body: { ...body, payment_method: method, delivery_note: note.trim(), idempotency_key: idempotencyKey, ...(to ? { receiver: toReceiver(to) } : {}) },
      });
      if (!data) {
        setError(t(errorKey(e)));
        if (e?.error.code === "coupon_invalid" || e?.error.code === "membership_ended") void quote.refetch(); // show why on the bill
        setPlacing(false);
        return;
      }
      useCart.getState().clear();
      void qc.invalidateQueries({ queryKey: ["orders"] });
      if (data.status === "awaiting_payment") {
        // Whatever happens there, the order page picks up from the server's
        // answer: pay again, pay cash or cancel.
        try {
          await goPay(api, data.id);
          return;
        } catch {
          /* the order page offers to pay */
        }
      }
      router.replace(`/orders/${data.id}`);
    } catch {
      setError(t("common.offline"));
      setPlacing(false);
    }
  }

  return (
    <div className="wrap page">
      <h1>{t("cart.title")}</h1>
      <p style={{ marginBottom: 24 }}>
        <Link href={`/restaurant/${cart.restaurant.id}`}>{cart.restaurant.name}</Link>
      </p>
      <div className="split">
        <div>
          <section className="section">
            <h2 className="sr">{t("order.items")}</h2>
            {group ? <Shared quote={q} code={group.code} /> : <CartLines />}
            {group ? null : <StartGroup restaurantId={cart.restaurant.id} />}
          </section>
          {signedIn ? (
            <>
              <fieldset className="section" style={{ borderBottom: "1px solid var(--line)" }}>
                <legend className="sr">{t("how.title")}</legend>
                <h2 aria-hidden="true">{t("how.title")}</h2>
                <div className="chips">
                  <RadioChip name="how" checked={!pickup} onChange={() => setFulfilment("delivery")}>
                    {t("how.delivery")}
                  </RadioChip>
                  {q?.pickup_available || pickup ? (
                    <RadioChip name="how" checked={pickup} onChange={() => setFulfilment("pickup")}>
                      {t("how.pickup")}
                    </RadioChip>
                  ) : null}
                </div>
                {pickup ? (
                  <div>
                    <p>{t("how.noFee")}</p>
                    {counter ? (
                      <p>
                        {t("how.from")}: <strong>{counter.address || counter.area}</strong>
                        <br />
                        {t("how.away", { distance: distance(distanceM(place, counter)) })}.{" "}
                        <a href={directionsUrl(counter.lat, counter.lng)} target="_blank" rel="noreferrer">
                          {t("how.directions")}
                        </a>
                      </p>
                    ) : null}
                  </div>
                ) : null}
              </fieldset>
              <fieldset className="section" style={{ borderBottom: "1px solid var(--line)" }}>
                <legend className="sr">{t("when.title")}</legend>
                <h2 aria-hidden="true">{t("when.title")}</h2>
                <div className="chips">
                  <RadioChip name="when" checked={!slot} onChange={() => setSlot(null)}>
                    {t("when.asap")}
                  </RadioChip>
                  <button type="button" className="chip" aria-pressed={!!slot} onClick={() => setOpen("time")}>
                    {slot ? slotText(t, locale, slot) : t("when.later")}
                  </button>
                </div>
                {slot ? <p className="muted">{t("when.changeHint")}</p> : null}
              </fieldset>
              {pickup ? null : (
                <section className="section">
                  <h2>{t("cart.address")}</h2>
                  {addresses.isLoading ? (
                    <Spinner />
                  ) : saved ? (
                    <>
                      <p>
                        <strong>{labelOf(t, saved)}</strong>
                        <br />
                        {saved.text}
                      </p>
                      {check.data?.warnings.map((w) => (
                        <p key={w.code} className="notice">
                          {t(`address.warn.${w.code}` as MessageKey, { place: check.data?.place?.area ?? "" })}
                        </p>
                      ))}
                      <div className="row">
                        <Button kind="link" onClick={() => setPicking(true)}>
                          {t("address.change")}
                        </Button>
                        <Button kind="link" onClick={() => setOpen("edit")}>
                          {t("address.edit")}
                        </Button>
                      </div>
                    </>
                  ) : (
                    <>
                      <p>{t("cart.addressNeeded")}</p>
                      <div className="row">
                        <Button kind="plain" onClick={() => setOpen("address")}>
                          {t("address.add")}
                        </Button>
                        {addresses.data?.length ? (
                          <Button kind="link" onClick={() => setPicking(true)}>
                            {t("web.chooseSaved")}
                          </Button>
                        ) : null}
                      </div>
                    </>
                  )}
                  <label className="option">
                    <input type="checkbox" checked={!!gift} onChange={(e) => changeGift(e.target.checked ? EMPTY_GIFT : null)} />
                    {t("gift.toggle")}
                  </label>
                  {gift ? <GiftFields value={gift} onChange={changeGift} showErrors={checkGift} /> : null}
                </section>
              )}
              <section className="section">
                <Field label={t("cart.note")} placeholder={t("cart.notePlaceholder")} value={note} maxLength={200} onChange={(e) => setNote(e.target.value)} />
              </section>
              {pickup ? null : (
                <fieldset className="section" style={{ borderBottom: "1px solid var(--line)" }}>
                  <legend className="sr">{t("cart.tip")}</legend>
                  <h2 aria-hidden="true">{t("cart.tip")}</h2>
                  <div className="chips">
                    {TIPS.map((v) => (
                      <RadioChip key={v} name="tip" checked={tip === v} onChange={() => setTip(v)}>
                        {v ? money(v) : t("cart.noTip")}
                      </RadioChip>
                    ))}
                  </div>
                </fieldset>
              )}
              <fieldset className="section">
                <legend className="sr">{t("cart.payment")}</legend>
                <h2 aria-hidden="true">{t("cart.payment")}</h2>
                <label className="option">
                  <input type="radio" name="pay" checked={method === "online"} onChange={() => setPayment("online")} />
                  {t("cart.online")}
                </label>
                {prepay ? null : (
                  <label className="option">
                    <input type="radio" name="pay" checked={method === "cod"} onChange={() => setPayment("cod")} />
                    {t("cart.cod")}
                  </label>
                )}
                {pickup ? <p className="muted">{t("how.prepay")}</p> : null}
                {canWallet ? (
                  <label className="option">
                    <input type="radio" name="pay" checked={method === "wallet"} onChange={() => setPayment("wallet")} />
                    {t("cart.wallet", { amount: money(q?.wallet_balance_paise ?? 0) })}
                  </label>
                ) : null}
              </fieldset>
            </>
          ) : null}
        </div>

        <aside className="sticky stack">
          {!ready ? (
            <Spinner />
          ) : !signedIn ? (
            <div className="panel">
              <div className="between strong">
                <span>{t("cart.itemTotal")}</span>
                <span>{money(cartRules.subtotalPaise(cart))}</span>
              </div>
              <p className="muted">{t("web.loginWhy")}</p>
              <Link className="btn wide" href={loginPath("/cart")}>
                {t("web.loginToOrder")}
              </Link>
            </div>
          ) : (
            <>
              <div className="panel">
                <h2>{t("offer.title")}</h2>
                {applied ? (
                  <div className="between">
                    <p className="good strong">
                      {t("offer.applied", { code: applied.code })}
                      {bill && couponSaving(bill) ? `. ${t("offer.youSave", { amount: money(couponSaving(bill)) })}` : ""}
                    </p>
                    <Button kind="link" onClick={() => setCoupon("")}>
                      {t("offer.remove")}
                    </Button>
                  </div>
                ) : problem ? (
                  <div className="between">
                    <p className="bad" role="alert">
                      {problem.code}: {t(problemKey(problem.problem), { amount: money(problem.gap_paise ?? 0) })}
                    </p>
                    <Button kind="link" onClick={() => setCoupon("")}>
                      {t("offer.remove")}
                    </Button>
                  </div>
                ) : best ? (
                  <div className="between">
                    <p>{t("offer.best", { amount: money(best.savings_paise), code: best.code })}</p>
                    <Button kind="link" onClick={() => setCoupon(best.code)}>
                      {t("offer.apply")}
                    </Button>
                  </div>
                ) : null}
                <div>
                  <Button kind="link" onClick={() => setOpen("offers")}>
                    {q?.offers.length ? `${t("offer.seeAll")} (${q.offers.length})` : t("offer.haveCode")}
                  </Button>
                </div>
              </div>
              {q?.member?.free_delivery_gap_paise ? (
                <p className="notice">{t("member.gap", { amount: money(q.member.free_delivery_gap_paise), name: q.member.name })}</p>
              ) : q?.member_offer && !quote.isError ? (
                <div className="panel">
                  <p>{t("member.offer", { name: q.member_offer.name, saving: money(q.member_offer.saving_paise) })}</p>
                  <p className="muted">{t("member.price", { amount: money(q.member_offer.price_paise), days: q.member_offer.days })}</p>
                  <div>
                    <Link href="/account/membership">{t("member.see")}</Link>
                  </div>
                </div>
              ) : null}
              <div className="panel" aria-busy={quote.isPlaceholderData}>
                <h2>{t("order.bill")}</h2>
                {quote.isError ? (
                  <>
                    <p className="bad" role="alert">
                      {quoteCode === "restaurant_closed" && !slot ? t("when.closedNow") : t(errorKey((quote.error as ApiFailure).body))}
                    </p>
                    {quoteCode === "restaurant_closed" || quoteCode === "slot_unavailable" ? (
                      <Button kind="plain" onClick={() => setOpen("time")}>
                        {t("when.later")}
                      </Button>
                    ) : null}
                  </>
                ) : bill ? (
                  <BillDetails bill={bill} hints pickup={pickup} />
                ) : (
                  <Spinner />
                )}
              </div>
              {q && !quote.isError ? (
                <p>
                  {slot
                    ? slotText(t, locale, slot)
                    : pickup
                      ? t("how.readyIn", { minutes: q.eta_minutes })
                      : `${t("cart.eta", { minutes: q.eta_minutes })} (${t("cart.distance", { distance: distance(q.bill.distance_m) })})`}
                </p>
              ) : null}
              {delayTexts(t, q?.delays).map((d) => (
                <p key={d} className="notice">
                  {d}
                </p>
              ))}
              {error ? (
                <p className="bad" role="alert">
                  {error}
                </p>
              ) : null}
              <Button wide busy={placing} disabled={!bill || quote.isError || quote.isPlaceholderData} onClick={() => void placeOrder()}>
                {!bill
                  ? t("cart.placeOrder")
                  : method === "online"
                    ? t("cart.payAndOrder", { amount: money(bill.total_paise) })
                    : `${t("cart.placeOrder")}, ${money(bill.total_paise)}`}
              </Button>
            </>
          )}
        </aside>
      </div>

      {open === "time" ? (
        <SlotPicker restaurantId={cart.restaurant.id} at={place} fulfilment={fulfilment} value={slot ?? undefined} onPick={setSlot} onClose={() => setOpen(null)} />
      ) : null}
      {open === "offers" ? <Offers offers={q?.offers ?? []} text={(o) => offerText(t, locale, o)} onApply={setCoupon} onClose={() => setOpen(null)} /> : null}
      {open === "address" || (open === "edit" && saved) ? (
        <Dialog title={t(open === "edit" ? "address.editTitle" : "address.addTitle")} onClose={() => setOpen(null)}>
          <AddressForm
            existing={open === "edit" ? saved : undefined}
            saveLabel={t("address.saveAndUse")}
            onSaved={(a) => {
              chooseAddress(a);
              setOpen(null);
            }}
          />
        </Dialog>
      ) : null}
    </div>
  );
}

/** Everyone's dishes and what each person's part comes to. */
function Shared({ quote: q, code }: { quote?: Quote; code: string }) {
  const { t, money } = useI18n();
  if (!q) return <Spinner />;
  return (
    <div className="stack">
      <ul className="stack" style={{ gap: 6 }}>
        {q.lines.map((l, n) => (
          <li key={n} className="between">
            <span>
              <VegMark veg={l.is_veg} /> {l.quantity} × {l.name}
              <span className="muted small">
                {l.options ? ` ${l.options.split(" · ").join(", ")}` : ""} {t("group.for", { name: l.for_name ?? "" })}
              </span>
            </span>
            <span>{money(l.unit_price_paise * l.quantity)}</span>
          </li>
        ))}
      </ul>
      {q.split ? (
        <div className="panel">
          <h3>{t("group.split")}</h3>
          {q.split.map((s, n) => (
            <div key={n} className="between">
              <span>{s.name}</span>
              <span>{money(s.share_paise)}</span>
            </div>
          ))}
          <p className="muted small">{t("group.splitHint")}</p>
        </div>
      ) : null}
      <p>
        <Link href={`/g/${code}`}>{t("group.see")}</Link>
      </p>
    </div>
  );
}

function Placing() {
  const { t } = useI18n();
  return (
    <div className="wrap page center">
      <Spinner />
      <p>{t("web.placing")}</p>
    </div>
  );
}

function Offers({
  offers,
  text,
  onApply,
  onClose,
}: {
  offers: Quote["offers"];
  text: (o: Quote["offers"][number]) => string;
  onApply: (code: string) => void;
  onClose: () => void;
}) {
  const { t, money } = useI18n();
  const [code, setCode] = useState("");
  const apply = (c: string) => {
    onApply(c);
    onClose();
  };
  return (
    <Dialog title={t("offer.title")} onClose={onClose}>
      <form
        className="row"
        style={{ alignItems: "end" }}
        onSubmit={(e) => {
          e.preventDefault();
          if (code.length >= 3) apply(code);
        }}
      >
        <div className="grow">
          <Field
            label={t("offer.haveCode")}
            placeholder={t("offer.codePlaceholder")}
            value={code}
            maxLength={20}
            autoComplete="off"
            onChange={(e) => setCode(e.target.value.replace(/\s/g, "").toUpperCase())}
          />
        </div>
        <Button type="submit" disabled={code.length < 3}>
          {t("offer.apply")}
        </Button>
      </form>
      {offers.length ? (
        <ul className="rows">
          {offers.map((o) => (
            <li key={o.code} className="between" style={{ paddingBlock: 14 }}>
              <div>
                <h3>{text(o)}</h3>
                <p>{o.title}</p>
                <p className="muted small">
                  {o.code}
                  {o.restaurant_only ? `. ${t("offer.restaurantOnly")}` : ""}
                  {o.min_order_paise ? `. ${t("offer.minOrder", { amount: money(o.min_order_paise) })}` : ""}
                </p>
                <p className={o.usable ? "good strong" : "offer"}>
                  {o.usable ? t("offer.youSave", { amount: money(o.savings_paise) }) : t("offer.addMore", { amount: money(o.gap_paise ?? 0) })}
                </p>
              </div>
              {o.usable ? (
                <Button kind="plain" onClick={() => apply(o.code)}>
                  {t("offer.apply")}
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      ) : (
        <p className="muted">{t("offer.none")}</p>
      )}
    </Dialog>
  );
}
