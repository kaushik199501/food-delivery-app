"use client";

import type { Address, AddressCheck, AddressInput } from "@fd/api-client";
import { errorKey } from "@fd/customer-core/errors";
import type { MessageKey } from "@fd/i18n/format";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";
import { type ApiFailure, fail, usePlace, useSaveAddress } from "@/lib/place";
import { useSession } from "@/lib/session";

import { DoorMap } from "./DoorMap";
import { locate } from "./PlacePicker";
import { Button, Field, RadioChip } from "./ui";

const LABELS = ["home", "work", "other"] as const;

/** Add or edit an address: put the pin on your door, then flat, street, landmark. */
export function AddressForm({ existing, saveLabel, onSaved }: { existing?: Address; saveLabel?: string; onSaved: (a: Address) => void }) {
  const { t } = useI18n();
  const { api } = useSession();
  const { place } = usePlace();
  const [start] = useState(() => ({ lat: existing?.lat ?? place.lat, lng: existing?.lng ?? place.lng }));
  const [pin, setPin] = useState(start);
  const [target, setTarget] = useState<typeof start | null>(null);
  const [f, setF] = useState({
    house: existing?.house ?? "",
    area: existing?.area ?? "",
    landmark: existing?.landmark ?? "",
    label: existing?.label ?? ("home" as AddressInput["label"]),
    label_note: existing?.label_note ?? "",
    make_default: existing?.is_default ?? false,
  });
  const [areaTyped, setAreaTyped] = useState(!!existing);
  const [check, setCheck] = useState<AddressCheck | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const save = useSaveAddress();
  const set = (patch: Partial<typeof f>) => {
    setF((v) => ({ ...v, ...patch }));
    setCheck(null);
  };

  async function moved(lat: number, lng: number) {
    setPin({ lat, lng });
    setCheck(null);
    if (areaTyped) return; // never overwrite what the customer wrote
    const { data } = await api.identity.GET("/v1/places/reverse", { params: { query: { lat, lng } } }).catch(() => ({ data: undefined }));
    const area = data?.place?.area;
    if (area) setF((v) => ({ ...v, area }));
  }

  async function here() {
    setError(null);
    try {
      const { coords } = await locate();
      setTarget({ lat: coords.latitude, lng: coords.longitude });
    } catch {
      setError(t("web.locationFailed"));
    }
  }

  async function submit(skipCheck: boolean) {
    setError(null);
    if (!f.house.trim()) return setError(t("address.houseNeeded"));
    if (f.area.trim().length < 3) return setError(t("address.areaNeeded"));
    const input: AddressInput = { ...f, ...pin, house: f.house.trim(), area: f.area.trim(), landmark: f.landmark.trim(), label_note: f.label === "other" ? f.label_note.trim() : "" };
    setBusy(true);
    try {
      if (!skipCheck) {
        const res = await api.identity.POST("/v1/me/addresses/check", { body: input });
        if (res.error) fail(res.error);
        if (res.data.warnings.length) {
          setCheck(res.data); // ask once; "It's correct" skips this
          return;
        }
      }
      onSaved(await save.mutateAsync({ id: existing?.id, input }));
    } catch (e) {
      setError(t(errorKey((e as ApiFailure).body)));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form
      className="stack"
      onSubmit={(e) => {
        e.preventDefault();
        void submit(false);
      }}
    >
      <p className="muted">{t("address.dragHint")}</p>
      <DoorMap start={start} target={target} onMove={(a, b) => void moved(a, b)} label={t("address.mapLabel")} />
      <div>
        <Button kind="link" onClick={() => void here()}>
          {t("web.useLocation")}
        </Button>
      </div>
      <Field label={t("address.house")} placeholder={t("address.housePlaceholder")} value={f.house} maxLength={100} autoComplete="address-line1" onChange={(e) => set({ house: e.target.value })} />
      <Field
        label={t("address.area")}
        placeholder={t("address.areaPlaceholder")}
        value={f.area}
        maxLength={200}
        autoComplete="address-line2"
        onChange={(e) => {
          setAreaTyped(true);
          set({ area: e.target.value });
        }}
      />
      <Field label={t("address.landmark")} placeholder={t("address.landmarkPlaceholder")} value={f.landmark} maxLength={100} onChange={(e) => set({ landmark: e.target.value })} />
      <fieldset className="stack">
        <legend className="strong" style={{ paddingBottom: 6 }}>
          {t("address.saveAs")}
        </legend>
        <div className="chips">
          {LABELS.map((l) => (
            <RadioChip key={l} name="label" checked={f.label === l} onChange={() => set({ label: l })}>
              {t(`address.label.${l}` as MessageKey)}
            </RadioChip>
          ))}
        </div>
      </fieldset>
      {f.label === "other" ? (
        <Field label={t("address.labelNote")} placeholder={t("address.labelNotePlaceholder")} value={f.label_note} maxLength={30} onChange={(e) => set({ label_note: e.target.value })} />
      ) : null}
      <label className="option">
        <input type="checkbox" checked={f.make_default} onChange={(e) => set({ make_default: e.target.checked })} />
        {t("address.makeDefault")}
      </label>
      {check ? (
        <div className="notice" role="alert">
          <strong>{t("address.checkTitle")}</strong>
          {check.warnings.map((w) => (
            <p key={w.code}>{t(`address.warn.${w.code}` as MessageKey, { place: check.place?.area ?? "" })}</p>
          ))}
        </div>
      ) : null}
      {error ? (
        <p className="bad" role="alert">
          {error}
        </p>
      ) : null}
      {check ? (
        <div className="row">
          <Button busy={busy} onClick={() => void submit(true)}>
            {t("address.saveAnyway")}
          </Button>
          <Button kind="link" onClick={() => setCheck(null)}>
            {t("address.fixIt")}
          </Button>
        </div>
      ) : (
        <Button type="submit" busy={busy}>
          {saveLabel ?? t("address.save")}
        </Button>
      )}
    </form>
  );
}
