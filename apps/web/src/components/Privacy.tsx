"use client";

import { collectMyData, consentLines, deleteProblem } from "@fd/customer-core/privacy";
import type { MessageKey } from "@fd/i18n/format";
import { useMutation, useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useWallet } from "@/lib/orders";
import { mine, useSession } from "@/lib/session";

import { Account } from "./Account";
import { Button, Dialog, Spinner } from "./ui";

export function Privacy() {
  const { t } = useI18n();
  return (
    <Account title={t("privacy.title")}>
      <Sections />
    </Account>
  );
}

/** What you agreed to and when, a copy of your data, and deleting your account (DPDP Act). */
function Sections() {
  const { t, date } = useI18n();
  const { api } = useSession();
  const [deleting, setDeleting] = useState(false);
  const me = useQuery({
    queryKey: ["my-data-identity"],
    meta: mine,
    queryFn: async () => {
      const { data } = await api.identity.GET("/v1/me/data", {});
      if (!data) throw new Error("my-data");
      return data;
    },
  });
  const download = useMutation({
    mutationFn: async () => {
      const blob = new Blob([JSON.stringify(await collectMyData(api), null, 2)], { type: "application/json" });
      const a = document.createElement("a");
      a.href = URL.createObjectURL(blob);
      a.download = "my-data.json";
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 10_000);
    },
  });
  return (
    <>
      <section className="section">
        <h2>{t("privacy.consentSection")}</h2>
        {me.isError ? <p className="bad">{t("common.error")}</p> : me.data ? null : <Spinner />}
        <ul>
          {consentLines(me.data?.consents ?? []).map((c, i) => (
            <li key={i} className="between">
              <span>{t(c.key, { what: t(`privacy.purpose.${c.purpose}` as MessageKey) })}</span>
              <span className="muted">{date(c.at, { dateStyle: "medium" })}</span>
            </li>
          ))}
        </ul>
        <Link href="/account/notifications">{t("privacy.offersLink")}</Link>
      </section>
      <section className="section">
        <h2>{t("privacy.downloadSection")}</h2>
        <p>{t("privacy.downloadHint")}</p>
        <div>
          <Button kind="plain" busy={download.isPending} onClick={() => download.mutate()}>
            {t("privacy.download")}
          </Button>
        </div>
        {download.isError ? (
          <p className="bad" role="alert">
            {t("common.error")}
          </p>
        ) : null}
      </section>
      <section className="section">
        <h2>{t("privacy.deleteSection")}</h2>
        <p>{t("privacy.deleteWhat")}</p>
        <p className="muted">{t("privacy.deleteKept")}</p>
        <div>
          <Button kind="link" onClick={() => setDeleting(true)}>
            {t("privacy.deleteStart")}
          </Button>
        </div>
      </section>
      {deleting ? <DeleteAccount onClose={() => setDeleting(false)} /> : null}
    </>
  );
}

function DeleteAccount({ onClose }: { onClose: () => void }) {
  const { t, money } = useI18n();
  const { api, logout } = useSession();
  const router = useRouter();
  const wallet = useWallet();
  const balance = wallet.data ?? 0;
  const [giveUp, setGiveUp] = useState(false);
  const remove = useMutation({
    mutationFn: async () => {
      const { error } = await api.identity.POST("/v1/me/delete", { body: { give_up_wallet_paise: giveUp ? balance : 0 } });
      if (error) throw new Error(deleteProblem(error.error.code));
    },
    onSuccess: async () => {
      router.replace("/");
      await logout();
    },
  });
  return (
    <Dialog
      title={t("privacy.deleteSection")}
      onClose={onClose}
      foot={
        <>
          <Button kind="plain" onClick={onClose}>
            {t("privacy.deleteCancel")}
          </Button>
          <Button kind="danger" busy={remove.isPending} disabled={!wallet.isSuccess || (balance > 0 && !giveUp)} onClick={() => remove.mutate()}>
            {t("privacy.deleteConfirm")}
          </Button>
        </>
      }
    >
      <p>{t("privacy.deleteWhat")}</p>
      {balance > 0 ? (
        <label className="option">
          <input type="checkbox" checked={giveUp} onChange={(e) => setGiveUp(e.target.checked)} />
          {t("privacy.giveUpWallet", { amount: money(balance) })}
        </label>
      ) : null}
      {remove.isError ? (
        <p className="bad" role="alert">
          {t(remove.error.message.startsWith("privacy.") ? (remove.error.message as MessageKey) : "common.error")}
        </p>
      ) : null}
    </Dialog>
  );
}
