import type { AddressCheck, AddressInput } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import * as Location from "expo-location";
import { router, useLocalSearchParams } from "expo-router";
import { useRef, useState } from "react";
import { Pressable, ScrollView, StyleSheet, Switch, View } from "react-native";

import { MapPin, type MapPinHandle } from "@/components/MapPin";
import { Button, Field, Screen, T } from "@/components/ui";
import { type AddressError, checkAddress, reversePlace, useAddresses, useSaveAddress } from "@/lib/addresses";
import { errorKey } from "@fd/customer-core/errors";
import { useI18n } from "@/lib/i18n";
import { DEFAULT_SPOT, useDeliverySpot } from "@/lib/location";
import { colors, radius, space } from "@/lib/theme";

type Label = AddressInput["label"];
const LABELS: Label[] = ["home", "work", "other"];

/** Add or edit an address: drag the map to your door, then flat, area, landmark. */
export default function EditAddressScreen() {
  const { t } = useI18n();
  const { id, pick } = useLocalSearchParams<{ id?: string; pick?: string }>();
  const existing = useAddresses().data?.find((a) => a.id === id);
  const { spot } = useDeliverySpot();
  const start = existing ?? (spot.fromDevice ? spot : DEFAULT_SPOT);

  const map = useRef<MapPinHandle>(null);
  const [pin, setPin] = useState({ lat: start.lat, lng: start.lng });
  const [house, setHouse] = useState(existing?.house ?? "");
  const [area, setArea] = useState(existing?.area ?? "");
  const [areaTyped, setAreaTyped] = useState(!!existing);
  const [landmark, setLandmark] = useState(existing?.landmark ?? "");
  const [label, setLabel] = useState<Label>(existing?.label ?? "home");
  const [labelNote, setLabelNote] = useState(existing?.label_note ?? "");
  const [makeDefault, setMakeDefault] = useState(existing?.is_default ?? false);
  const [warnings, setWarnings] = useState<AddressCheck["warnings"] | null>(null);
  const [pinArea, setPinArea] = useState("");
  const [checking, setChecking] = useState(false);
  const [locating, setLocating] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const save = useSaveAddress();

  const input: AddressInput = {
    label, label_note: label === "other" ? labelNote.trim() : "", house: house.trim(), area: area.trim(),
    landmark: landmark.trim(), lat: pin.lat, lng: pin.lng, make_default: makeDefault,
  };

  async function onPinMove(lat: number, lng: number) {
    setPin({ lat, lng });
    setWarnings(null);
    if (areaTyped) return; // never overwrite what the customer wrote
    const found = (await reversePlace(lat, lng)) ?? (await deviceArea(lat, lng));
    if (found) setArea(found);
  }

  async function useMyLocation() {
    setLocating(true);
    setError(null);
    try {
      const { status } = await Location.requestForegroundPermissionsAsync();
      if (status !== "granted") {
        setError(t("address.locationDenied"));
        return;
      }
      const pos = await Location.getCurrentPositionAsync({ accuracy: Location.Accuracy.High });
      map.current?.moveTo(pos.coords.latitude, pos.coords.longitude);
    } catch {
      setError(t("address.locationFailed"));
    } finally {
      setLocating(false);
    }
  }

  async function onSave(skipCheck: boolean) {
    setError(null);
    if (!house.trim()) return setError(t("address.houseNeeded"));
    if (area.trim().length < 3) return setError(t("address.areaNeeded"));
    try {
      if (!skipCheck) {
        setChecking(true);
        const res = await checkAddress(input);
        if (res.warnings.length) {
          setPinArea(res.place?.area ?? "");
          setWarnings(res.warnings); // ask once; "Save anyway" skips this
          return;
        }
      }
      await save.mutateAsync({ id: existing?.id, input });
      router.back();
    } catch (e) {
      setError(t(errorKey((e as AddressError).body)));
    } finally {
      setChecking(false);
    }
  }

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
        <T variant="title" accessibilityRole="header">
          {existing ? t("address.editTitle") : t("address.addTitle")}
        </T>
        <T variant="muted">{t("address.dragHint")}</T>
        <MapPin ref={map} lat={start.lat} lng={start.lng} onMove={onPinMove} label={t("address.mapLabel")} />
        <Button kind="link" title={t("address.useMyLocation")} onPress={useMyLocation} loading={locating} />

        <Field label={t("address.house")} placeholder={t("address.housePlaceholder")} value={house}
          onChangeText={(v) => { setHouse(v); setWarnings(null); }} maxLength={100} />
        <Field label={t("address.area")} placeholder={t("address.areaPlaceholder")} value={area}
          onChangeText={(v) => { setArea(v); setAreaTyped(true); setWarnings(null); }} maxLength={200} multiline />
        <Field label={t("address.landmark")} placeholder={t("address.landmarkPlaceholder")} value={landmark}
          onChangeText={setLandmark} maxLength={100} />

        <T variant="muted">{t("address.saveAs")}</T>
        <View style={styles.row}>
          {LABELS.map((l) => (
            <Pressable key={l} accessibilityRole="radio" accessibilityState={{ selected: label === l }}
              onPress={() => setLabel(l)} style={[styles.chip, label === l && styles.chipOn]}>
              <T style={label === l ? styles.chipTextOn : undefined}>{t(`address.label.${l}` as MessageKey)}</T>
            </Pressable>
          ))}
        </View>
        {label === "other" ? (
          <Field label={t("address.labelNote")} placeholder={t("address.labelNotePlaceholder")} value={labelNote}
            onChangeText={setLabelNote} maxLength={30} />
        ) : null}
        <View style={styles.switchRow}>
          <T style={styles.flex}>{t("address.makeDefault")}</T>
          <Switch value={makeDefault} onValueChange={setMakeDefault} accessibilityLabel={t("address.makeDefault")} />
        </View>

        {warnings?.length ? (
          <View style={styles.warn} accessibilityLiveRegion="polite">
            <T style={styles.warnTitle}>{t("address.checkTitle")}</T>
            {warnings.map((w) => (
              <T key={w.code}>• {t(`address.warn.${w.code}` as MessageKey, { place: pinArea })}</T>
            ))}
          </View>
        ) : null}
        {error ? <T variant="error" accessibilityLiveRegion="polite">{error}</T> : null}
      </ScrollView>
      <View style={styles.footer}>
        {warnings?.length ? (
          <>
            <Button title={t("address.saveAnyway")} onPress={() => onSave(true)} loading={save.isPending} />
            <Button kind="link" title={t("address.fixIt")} onPress={() => setWarnings(null)} />
          </>
        ) : (
          <Button title={pick === "1" ? t("address.saveAndUse") : t("address.save")} onPress={() => onSave(false)}
            loading={checking || save.isPending} />
        )}
      </View>
    </Screen>
  );
}

/** The phone's own geocoder, when the server has no map key. */
async function deviceArea(lat: number, lng: number): Promise<string | null> {
  try {
    const [p] = await Location.reverseGeocodeAsync({ latitude: lat, longitude: lng });
    if (!p) return null;
    return [p.street ?? p.name, p.district ?? p.subregion, [p.city, p.postalCode].filter(Boolean).join(" ")].filter(Boolean).join(", ") || null;
  } catch {
    return null;
  }
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  body: { gap: space.md, paddingBottom: space.lg },
  row: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
  chip: { minHeight: 44, paddingHorizontal: space.md, justifyContent: "center", borderRadius: radius.lg, borderWidth: 1.5, borderColor: colors.border },
  chipOn: { borderColor: colors.brand, backgroundColor: "#FDECEE" },
  chipTextOn: { color: colors.brandDark },
  switchRow: { flexDirection: "row", alignItems: "center", gap: space.md, minHeight: 44 },
  warn: { backgroundColor: "#FFF7E6", borderRadius: radius.md, padding: space.md, gap: space.xs, borderWidth: 1, borderColor: "#F5C56B" },
  warnTitle: { fontWeight: "600" },
  footer: { paddingVertical: space.sm, gap: space.xs },
});
