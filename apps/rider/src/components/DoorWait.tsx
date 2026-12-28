import type { Unreachable } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import * as ImagePicker from "expo-image-picker";
import { useEffect, useState } from "react";
import { Linking, StyleSheet, View } from "react-native";

import { Button, Card, Notice, Progress, T } from "@/components/ui";
import { config } from "@/lib/config";
import { errorKey } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { useOutbox } from "@/lib/outbox";
import { maskedCallUrl } from "@/lib/messages";
import { isNetworkError } from "@/lib/queue";
import { api } from "@/lib/session";
import { space } from "@/lib/theme";

function mmss(ms: number): string {
  const s = Math.max(0, Math.ceil(ms / 1000));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

/**
 * Customer not answering at the door: wait the set time, call them, take a
 * photo of the door, then close the trip (it is still paid). Each step says
 * what's left, so the rider never has to guess.
 */
export function DoorWait({ orderId, code, onClosed }: { orderId: string; code: string; onClosed: (u: Unreachable) => void }) {
  const { t } = useI18n();
  const qc = useQueryClient();
  const [error, setError] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const key = ["door", orderId];

  const state = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, response } = await api.dispatch.GET("/v1/dispatch/rider/trips/{orderID}/unreachable", { params: { path: { orderID: orderId } } });
      if (response.status === 404) return null;
      if (!data) throw new Error("door");
      return data;
    },
  });
  const u = state.data;

  useEffect(() => {
    if (!u || u.closed_at) return;
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, [u]);

  const start = useMutation({
    mutationFn: async () => {
      const { data, error: body } = await api.dispatch.POST("/v1/dispatch/rider/trips/{orderID}/unreachable", { params: { path: { orderID: orderId } } });
      if (body || !data) throw Object.assign(new Error("start"), { body });
      return data;
    },
    onMutate: () => setError(null),
    onSuccess: (d) => qc.setQueryData(key, d),
    onError: (e: Error & { body?: unknown }) => setError(t(errorKey(e.body))),
  });

  const call = useMutation({
    mutationFn: async () => {
      // Ring the customer through the masked line (our number plus a PIN).
      api.notify
        .POST("/v1/notify/calls", { body: { order_id: orderId } })
        .then(({ data }) => {
          if (data) return Linking.openURL(maskedCallUrl(data.number, data.pin));
          if (config.maskedCallNumber) return Linking.openURL(`tel:${config.maskedCallNumber}`);
        })
        .catch(() => undefined);
      try {
        const { data, error: body } = await api.dispatch.POST("/v1/dispatch/rider/trips/{orderID}/unreachable/call", { params: { path: { orderID: orderId } } });
        if (body || !data) throw Object.assign(new Error("call"), { body });
        return data;
      } catch (e) {
        // No signal at the door: count it when the phone is back online.
        if (isNetworkError(e)) {
          await useOutbox.getState().add({ kind: "call", orderId, at: Date.now() });
          return null;
        }
        throw e;
      }
    },
    // Optimistic: the count goes up at once.
    onMutate: () => {
      const before = qc.getQueryData<Unreachable>(key);
      if (before) qc.setQueryData<Unreachable>(key, { ...before, calls: before.calls + 1 });
      return { before };
    },
    onSuccess: (d) => d && qc.setQueryData(key, d),
    onError: (e: Error & { body?: unknown }, _v, ctx) => {
      qc.setQueryData(key, ctx?.before);
      setError(t(errorKey(e.body)));
    },
  });

  const close = useMutation({
    mutationFn: async () => {
      const perm = await ImagePicker.requestCameraPermissionsAsync();
      if (!perm.granted) throw Object.assign(new Error("camera"), { camera: true });
      const shot = await ImagePicker.launchCameraAsync({ mediaTypes: ["images"], quality: 0.5 });
      if (shot.canceled || !shot.assets[0]) return null;
      const a = shot.assets[0];
      const form = new FormData();
      // React Native's FormData takes a file as { uri, name, type }.
      form.append("photo", { uri: a.uri, name: "door.jpg", type: a.mimeType ?? "image/jpeg" } as unknown as Blob);
      const { data, error: body } = await api.dispatch.POST("/v1/dispatch/rider/trips/{orderID}/unreachable/close", {
        params: { path: { orderID: orderId } },
        body: form as never,
        bodySerializer: () => form,
      });
      if (body || !data) throw Object.assign(new Error("close"), { body });
      return data;
    },
    onMutate: () => setError(null),
    onSuccess: (d) => {
      if (!d) return;
      qc.setQueryData(key, d);
      onClosed(d);
    },
    onError: (e: Error & { body?: unknown; camera?: boolean }) => setError(e.camera ? t("rider.door.needCamera") : t(errorKey(e.body))),
  });

  if (state.isLoading) return null;

  if (!u) {
    return (
      <View style={styles.box}>
        <Button kind="outline" title={t("rider.door.start")} loading={start.isPending} onPress={() => start.mutate()} />
        {error ? <T variant="error">{error}</T> : null}
      </View>
    );
  }

  const waitLeft = Date.parse(u.wait_until) - now;
  const total = Date.parse(u.wait_until) - Date.parse(u.started_at);
  const callsLeft = Math.max(0, u.calls_needed - u.calls);
  const ready = waitLeft <= 0 && callsLeft === 0;

  return (
    <Card accent>
      <T variant="title">{t("rider.door.title")}</T>
      <T variant="muted">{t("rider.door.hint", { code })}</T>
      <Progress value={1 - waitLeft / total} label={t("rider.door.waiting", { time: mmss(waitLeft) })} />
      <T>{waitLeft > 0 ? t("rider.door.waiting", { time: mmss(waitLeft) }) : t("rider.door.waitDone")}</T>
      <T>{callsLeft > 0 ? t("rider.door.callsLeft", { done: u.calls, needed: u.calls_needed }) : t("rider.door.callsDone")}</T>
      <Button kind="outline" title={t("rider.door.call")} loading={call.isPending} onPress={() => call.mutate()} />
      <Notice tone="info">
        <T>{u.outcome === "return" ? t("rider.door.thenReturn") : t("rider.door.thenDiscard")}</T>
      </Notice>
      <Button title={t("rider.door.photo")} disabled={!ready} loading={close.isPending} onPress={() => close.mutate()} />
      {error ? (
        <T variant="error" accessibilityLiveRegion="polite">
          {error}
        </T>
      ) : null}
    </Card>
  );
}

const styles = StyleSheet.create({
  box: { gap: space.sm },
});
