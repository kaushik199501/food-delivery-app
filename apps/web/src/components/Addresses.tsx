"use client";

import type { Address } from "@fd/api-client";
import { labelOf } from "@fd/customer-core/addresses";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useAddresses, useEditAddresses } from "@/lib/place";

import { Account } from "./Account";
import { AddressForm } from "./AddressForm";
import { Button, Dialog, Retry, Spinner } from "./ui";

export function Addresses() {
  const { t } = useI18n();
  return (
    <Account title={t("address.title")}>
      <List />
    </Account>
  );
}

function List() {
  const { t } = useI18n();
  const list = useAddresses();
  const change = useEditAddresses();
  const [form, setForm] = useState<Address | "new" | null>(null);
  const [deleting, setDeleting] = useState<Address | null>(null);
  if (list.isError && !list.data) return <Retry onRetry={() => void list.refetch()} />;
  if (!list.data) return <Spinner />;
  return (
    <>
      {list.data.length ? null : <p className="muted">{t("address.none")}</p>}
      <ul className="rows">
        {list.data.map((a) => (
          <li key={a.id} style={{ paddingBlock: 14 }}>
            <h3>
              {labelOf(t, a)} {a.is_default ? <span className="rating">{t("address.default")}</span> : null}
            </h3>
            <p>{a.text}</p>
            <div className="row" style={{ gap: "0 20px" }}>
              <Button kind="link" onClick={() => setForm(a)}>
                {t("address.edit")}
              </Button>
              {a.is_default ? null : (
                <Button kind="link" onClick={() => change.mutate({ kind: "default", id: a.id })}>
                  {t("address.makeDefault")}
                </Button>
              )}
              <Button kind="link" onClick={() => setDeleting(a)}>
                {t("address.delete")}
              </Button>
            </div>
          </li>
        ))}
      </ul>
      {change.isError ? (
        <p className="bad" role="alert">
          {t("common.error")}
        </p>
      ) : null}
      <div>
        <Button onClick={() => setForm("new")}>{t("address.add")}</Button>
      </div>
      {form ? (
        <Dialog title={t(form === "new" ? "address.addTitle" : "address.editTitle")} onClose={() => setForm(null)}>
          <AddressForm existing={form === "new" ? undefined : form} onSaved={() => setForm(null)} />
        </Dialog>
      ) : null}
      {deleting ? (
        <Dialog
          title={t("address.deleteTitle")}
          onClose={() => setDeleting(null)}
          foot={
            <>
              <Button kind="plain" onClick={() => setDeleting(null)}>
                {t("common.cancel")}
              </Button>
              <Button
                kind="danger"
                onClick={() => {
                  change.mutate({ kind: "delete", id: deleting.id });
                  setDeleting(null);
                }}
              >
                {t("address.delete")}
              </Button>
            </>
          }
        >
          <p>{deleting.text}</p>
        </Dialog>
      ) : null}
    </>
  );
}
