"use client";

import type { Address } from "@fd/api-client";
import { labelOf } from "@fd/customer-core/addresses";
import { usePathname, useRouter } from "next/navigation";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";
import { useAddresses, usePlace } from "@/lib/place";
import { useSession } from "@/lib/session";
import { AREAS } from "@/lib/spot";
import { loginPath } from "@/lib/urls";

import { AddressForm } from "./AddressForm";
import { Icon } from "./icons";
import { Button, Dialog, Spinner } from "./ui";

/** Asks the browser for this device's position. */
export function locate(): Promise<GeolocationPosition> {
  return new Promise((ok, no) => {
    if (!navigator.geolocation) no(new Error("no geolocation"));
    else navigator.geolocation.getCurrentPosition(ok, no, { enableHighAccuracy: true, timeout: 12_000, maximumAge: 60_000 });
  });
}

/** Where to deliver: a saved address, here, or a part of the city. */
export function PlacePicker({ onClose }: { onClose: () => void }) {
  const { t, locale } = useI18n();
  const { place, choose, chooseAddress } = usePlace();
  const { ready, signedIn } = useSession();
  const router = useRouter();
  const path = usePathname();
  const addresses = useAddresses();
  const [adding, setAdding] = useState(false);
  const [locating, setLocating] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const use = (a: Address) => {
    chooseAddress(a);
    onClose();
  };

  if (adding) {
    return (
      <Dialog title={t("address.addTitle")} onClose={onClose}>
        <AddressForm saveLabel={t("address.saveAndUse")} onSaved={use} />
      </Dialog>
    );
  }

  async function here() {
    setLocating(true);
    setError(null);
    try {
      const { coords } = await locate();
      choose({ lat: coords.latitude, lng: coords.longitude, label: t("web.nearYou") });
      onClose();
    } catch (e) {
      setError(t((e as GeolocationPositionError).code === 1 ? "web.locationDenied" : "web.locationFailed"));
      setLocating(false);
    }
  }

  return (
    <Dialog title={t("address.chooseTitle")} onClose={onClose}>
      <Button kind="plain" busy={locating} onClick={() => void here()}>
        <Icon name="pin" />
        {t("web.useLocation")}
      </Button>
      {error ? (
        <p className="bad" role="alert">
          {error}
        </p>
      ) : null}

      {signedIn ? (
        <section className="stack">
          <h3>{t("address.title")}</h3>
          {addresses.isLoading ? <Spinner /> : null}
          <ul className="rows">
            {addresses.data?.map((a) => (
              <li key={a.id}>
                <label className="option" style={{ paddingBlock: 10 }}>
                  <input type="radio" name="address" checked={place.address?.id === a.id} onChange={() => use(a)} onClick={() => place.address?.id === a.id && onClose()} />
                  <span className="grow">
                    <strong>{labelOf(t, a)}</strong>
                    <br />
                    <span className="muted">{a.text}</span>
                  </span>
                </label>
              </li>
            ))}
          </ul>
          <div>
            <Button kind="link" onClick={() => setAdding(true)}>
              {t("address.add")}
            </Button>
          </div>
        </section>
      ) : ready ? (
        <div>
          <Button
            kind="link"
            onClick={() => {
              onClose();
              router.push(loginPath(path));
            }}
          >
            {t("web.loginForAddresses")}
          </Button>
        </div>
      ) : null}

      <section className="stack">
        <h3>{t("web.pickArea")}</h3>
        <div className="chips">
          {AREAS.map((a) => (
            <button
              key={a.name.en}
              type="button"
              className="chip"
              onClick={() => {
                choose({ lat: a.lat, lng: a.lng, label: a.name[locale] });
                onClose();
              }}
            >
              {a.name[locale]}
            </button>
          ))}
        </div>
      </section>
    </Dialog>
  );
}
