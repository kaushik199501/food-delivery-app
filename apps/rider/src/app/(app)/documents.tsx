import type { KYCInput, RiderProfile, Vehicle } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { router } from "expo-router";
import { useState } from "react";
import { ScrollView, StyleSheet, View } from "react-native";

import { Button, Card, Chip, Field, Notice, Screen, T } from "@/components/ui";
import { errorKey } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { api, useSession } from "@/lib/session";
import { colors, space } from "@/lib/theme";

const VEHICLES: Vehicle[] = ["scooter", "motorbike", "ev_scooter", "bicycle"];
type FieldName = keyof KYCInput;

/**
 * Documents (KYC) and work zone. One screen, plain questions, examples in
 * every box, and each problem shown under the box it belongs to.
 */
export default function Documents() {
  const { t } = useI18n();
  const qc = useQueryClient();
  const name = useSession((s) => s.tokens?.user.full_name ?? "");

  const profile = useQuery({
    queryKey: ["profile"],
    queryFn: async () => {
      const { data, error } = await api.dispatch.GET("/v1/dispatch/rider/profile");
      if (error || !data) throw new Error("profile");
      return data;
    },
  });
  const zones = useQuery({
    queryKey: ["zones"],
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/zones");
      if (error || !data) throw new Error("zones");
      return data.zones;
    },
    staleTime: 5 * 60_000,
  });

  const p = profile.data;
  const done = p?.kyc_status === "verified";

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
        <T variant="title" accessibilityRole="header">
          {t("rider.docs.title")}
        </T>
        {p ? done ? <Verified p={p} /> : <KycForm p={p} defaultName={name} onSaved={(np) => qc.setQueryData(["profile"], np)} /> : <T>{t("common.wait")}</T>}

        {(zones.data?.length ?? 0) > 0 ? (
          <Card>
            <T variant="title">{t("rider.zone.title")}</T>
            <T variant="muted">{t("rider.zone.hint")}</T>
            <View style={styles.wrap} accessibilityRole="radiogroup">
              {zones.data?.map((z) => (
                <ZoneChip key={z.id} id={z.id} name={z.name} on={p?.zone_id === z.id} />
              ))}
            </View>
          </Card>
        ) : null}

        {done ? <Button title={t("rider.docs.startWork")} onPress={() => router.replace("/")} /> : null}
      </ScrollView>
    </Screen>
  );
}

function ZoneChip({ id, name, on }: { id: string; name: string; on: boolean }) {
  const qc = useQueryClient();
  const save = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.dispatch.PUT("/v1/dispatch/rider/profile/zone", { body: { zone_id: id } });
      if (error || !data) throw new Error("zone");
      return data;
    },
    // Optimistic: the chip lights up at once; rolled back if the save fails.
    onMutate: () => {
      const before = qc.getQueryData<RiderProfile>(["profile"]);
      qc.setQueryData<RiderProfile>(["profile"], (p) => (p ? { ...p, zone_id: id } : p));
      return { before };
    },
    onError: (_e, _v, ctx) => qc.setQueryData(["profile"], ctx?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: ["home"] }),
  });
  return <Chip label={name} on={on} onPress={() => save.mutate()} />;
}

function Verified({ p }: { p: RiderProfile }) {
  const { t } = useI18n();
  return (
    <Card accent>
      <T variant="title">✓ {t("rider.docs.verified")}</T>
      <T>{p.full_name}</T>
      <T variant="muted">
        {t(`rider.vehicle.${p.vehicle as Vehicle}`)}
        {p.vehicle_number ? ` · ${p.vehicle_number}` : ""}
      </T>
      <T variant="muted">
        PAN {p.masked.pan} · {t("rider.docs.bank")} {p.masked.bank_account}
      </T>
      <T variant="muted">{t("rider.docs.changeHint")}</T>
    </Card>
  );
}

function KycForm({ p, defaultName, onSaved }: { p: RiderProfile; defaultName: string; onSaved: (p: RiderProfile) => void }) {
  const { t } = useI18n();
  const [form, setForm] = useState<KYCInput>({
    full_name: p.full_name || defaultName,
    vehicle: (p.vehicle || "scooter") as Vehicle,
    vehicle_number: p.vehicle_number,
    licence_number: "",
    pan: "",
    bank_account: "",
    ifsc: p.masked.ifsc ?? "",
  });
  const [errors, setErrors] = useState<Partial<Record<FieldName, string>>>({});
  const [message, setMessage] = useState<string | null>(null);
  const set = (k: FieldName) => (v: string) => {
    setForm((f) => ({ ...f, [k]: v }));
    setErrors((e) => ({ ...e, [k]: undefined }));
  };
  const motor = form.vehicle !== "bicycle";

  const submit = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.dispatch.PUT("/v1/dispatch/rider/profile/kyc", { body: form });
      if (error || !data) throw Object.assign(new Error("kyc"), { body: error });
      return data;
    },
    onMutate: () => setMessage(null),
    onSuccess: (np) => {
      onSaved(np);
      if (np.kyc_status !== "verified") setMessage(t("rider.docs.someFailed"));
    },
    onError: (e: Error & { body?: { error?: { fields?: Record<string, string> } } }) => {
      const fields = e.body?.error?.fields;
      if (fields) setErrors(fields as Partial<Record<FieldName, string>>);
      else setMessage(t(errorKey(e.body)));
    },
  });

  const failed = Object.entries(p.checks).filter(([, c]) => c.status === "failed");
  return (
    <>
      <T variant="muted">{t("rider.docs.why")}</T>
      {failed.length > 0 ? (
        <Notice tone="danger">
          <T>{t("rider.docs.failedTitle")}</T>
          {failed.map(([k, c]) => (
            <T key={k} variant="muted">
              • {t(`rider.docs.check.${k as "pan" | "bank" | "licence"}`)}: {c.note}
            </T>
          ))}
        </Notice>
      ) : null}
      <Field label={t("rider.docs.name")} value={form.full_name} onChangeText={set("full_name")} autoComplete="name" error={errors.full_name} />
      <T variant="muted">{t("rider.docs.vehicle")}</T>
      <View style={styles.wrap} accessibilityRole="radiogroup">
        {VEHICLES.map((v) => (
          <Chip key={v} label={t(`rider.vehicle.${v}`)} on={form.vehicle === v} onPress={() => set("vehicle")(v)} />
        ))}
      </View>
      {motor ? (
        <>
          <Field
            label={t("rider.docs.plate")}
            placeholder="WB02AB1234"
            autoCapitalize="characters"
            value={form.vehicle_number}
            onChangeText={set("vehicle_number")}
            error={errors.vehicle_number}
          />
          <Field
            label={t("rider.docs.licence")}
            placeholder="WB0620190012345"
            autoCapitalize="characters"
            value={form.licence_number}
            onChangeText={set("licence_number")}
            error={errors.licence_number}
          />
        </>
      ) : null}
      <Field label="PAN" placeholder="ABCPD1234E" autoCapitalize="characters" value={form.pan} onChangeText={set("pan")} error={errors.pan} />
      <T variant="muted">{t("rider.docs.bankHint")}</T>
      <Field
        label={t("rider.docs.account")}
        keyboardType="number-pad"
        value={form.bank_account}
        onChangeText={(v) => set("bank_account")(v.replace(/\D/g, ""))}
        error={errors.bank_account}
      />
      <Field label="IFSC" placeholder="SBIN0001234" autoCapitalize="characters" value={form.ifsc} onChangeText={set("ifsc")} error={errors.ifsc} />
      {message ? (
        <T variant="error" accessibilityLiveRegion="polite">
          {message}
        </T>
      ) : null}
      <Button title={t("rider.docs.submit")} loading={submit.isPending} onPress={() => submit.mutate()} />
      <T variant="muted" style={styles.small}>
        {t("rider.docs.privacy")}
      </T>
    </>
  );
}

const styles = StyleSheet.create({
  body: { gap: space.md, paddingBottom: space.xl },
  wrap: { flexDirection: "row", flexWrap: "wrap", gap: space.sm },
  small: { color: colors.textMuted },
});
