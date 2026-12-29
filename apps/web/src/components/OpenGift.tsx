"use client";

import type { GiftLook } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import { giftCode } from "@fd/customer-core/rewards";
import { useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { type FormEvent, useCallback, useEffect, useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import { loginPath } from "@/lib/urls";

import { Button, Field } from "./ui";

// Holds the code while someone logs in, so it never goes into an address our server sees.
const KEEP = "fd_gift";

/** Whoever has the link or the code sees the card and puts it in their wallet. */
export function OpenGift() {
  const { t, money, date } = useI18n();
  const { api, signedIn } = useSession();
  const router = useRouter();
  const qc = useQueryClient();
  const [typed, setTyped] = useState("");
  const [card, setCard] = useState<{ code: string; look: GiftLook } | null>(null);
  const [added, setAdded] = useState<{ amount: number; balance: number } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const open = useCallback(
    async (pasted: string) => {
      const code = giftCode(pasted);
      if (!code) return setError(t("giftcard.err.unknown"));
      setBusy(true);
      setError(null);
      try {
        const { data, error: e } = await api.orders.POST("/v1/gift-cards/look", { body: { code } });
        if (data) setCard({ code, look: data });
        else setError(t(errorKey(e)));
      } catch {
        setError(t("common.offline"));
      }
      setBusy(false);
    },
    [api, t],
  );

  useEffect(() => {
    const read = () => {
      const code = window.location.hash.slice(1) || sessionStorage.getItem(KEEP);
      sessionStorage.removeItem(KEEP);
      if (code) void open(code);
    };
    read();
    window.addEventListener("hashchange", read);
    return () => window.removeEventListener("hashchange", read);
  }, [open]);

  async function add() {
    if (!card) return;
    if (!signedIn) {
      sessionStorage.setItem(KEEP, card.code);
      router.push(loginPath("/gift"));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const { data, error: e } = await api.orders.POST("/v1/gift-cards/redeem", { body: { code: card.code } });
      if (data) {
        setAdded({ amount: data.amount_paise, balance: data.balance_paise });
        window.history.replaceState(null, "", "/gift");
        void qc.invalidateQueries({ queryKey: ["wallet"] });
      } else setError(t(errorKey(e)));
    } catch {
      setError(t("common.offline"));
    }
    setBusy(false);
  }

  const problem = error ? (
    <p className="notice bad-box" role="alert">
      {error}
    </p>
  ) : null;

  if (added) {
    return (
      <div className="wrap narrow page stack">
        <h1>{t("giftcard.got")}</h1>
        <p className="notice good-box" role="status">
          {t("giftcard.added", { amount: money(added.amount), balance: money(added.balance) })}
        </p>
        <div className="row">
          <Link className="btn" href="/">
            {t("invite.order")}
          </Link>
          <Link href="/account/wallet">{t("wallet.title")}</Link>
        </div>
      </div>
    );
  }
  if (card) {
    const { look } = card;
    return (
      <div className="wrap narrow page stack">
        <h1>{look.from_name ? t("giftcard.gotFrom", { name: look.from_name }) : t("giftcard.got")}</h1>
        <div className="gift-card">
          {look.to_name ? <p>{t("giftcard.dear", { name: look.to_name })}</p> : null}
          <strong>{money(look.amount_paise)}</strong>
          {look.message ? <p className="words">{look.message}</p> : null}
        </div>
        {look.status === "active" ? (
          <>
            {problem}
            <div>
              <Button busy={busy} onClick={() => void add()}>
                {signedIn ? t("giftcard.add", { amount: money(look.amount_paise) }) : t("giftcard.login")}
              </Button>
            </div>
            {look.expires_at ? <p className="muted">{t("giftcard.until", { date: date(look.expires_at, { day: "numeric", month: "long", year: "numeric" }) })}</p> : null}
          </>
        ) : (
          <p className="notice bad-box">{t(look.status === "redeemed" ? "giftcard.err.used" : look.status === "cancelled" ? "giftcard.err.back" : "giftcard.err.expired")}</p>
        )}
      </div>
    );
  }
  return (
    <form
      className="wrap narrow page stack"
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        void open(typed);
      }}
    >
      <h1>{t("giftcard.have")}</h1>
      <Field label={t("giftcard.code")} value={typed} autoComplete="off" autoCapitalize="characters" spellCheck={false} onChange={(e) => setTyped(e.target.value)} />
      {problem}
      <div>
        <Button type="submit" busy={busy} disabled={!typed.trim()}>
          {t("giftcard.see")}
        </Button>
      </div>
    </form>
  );
}
