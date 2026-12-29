import type { OrderHelp, Ticket, TicketIssue } from "@fd/api-client";
import { formatMoney } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import * as ImagePicker from "expo-image-picker";
import { router, useLocalSearchParams } from "expo-router";
import { useState } from "react";
import { ActivityIndicator, Image, Pressable, ScrollView, StyleSheet, TextInput, View } from "react-native";

import { VegMark } from "@/components/food";
import { Button, Screen, T } from "@/components/ui";
import { errorKey } from "@fd/customer-core/errors";
import {
  canRefundToSource,
  ISSUE_TEXT,
  ITEM_ISSUES,
  MAX_PHOTOS,
  missingStep,
  pickedLines,
  pickedValue,
  type Picks,
  setPick,
  ticketState,
} from "@fd/customer-core/help";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, fontFamily, fontSize, radius, space, touch } from "@/lib/theme";

type Photo = { uri: string; type: string };

/**
 * Help with one order: pick what went wrong, then (for food problems) the
 * dishes and a photo. Small problems are refunded on the spot; the rest go
 * to a person, who answers here and by notification.
 */
export default function HelpScreen() {
  const { id = "" } = useLocalSearchParams<{ id: string }>();
  const { t, locale } = useI18n();
  const qc = useQueryClient();
  const [issue, setIssue] = useState<TicketIssue | null>(null);
  const [picks, setPicks] = useState<Picks>({});
  const [photos, setPhotos] = useState<Photo[]>([]);
  const [note, setNote] = useState("");
  const [refundTo, setRefundTo] = useState<"wallet" | "source">("wallet");
  const [error, setError] = useState<string | null>(null);

  const help = useQuery({
    queryKey: ["order", id, "help"],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}/help", { params: { path: { id } } });
      if (error) throw new Error(error.error.code);
      return data;
    },
    // An open complaint is answered by a person: look again now and then.
    refetchInterval: (q) => (q.state.data?.ticket?.status === "open" ? 60_000 : false),
  });
  const order = useQuery({
    queryKey: ["order", id],
    queryFn: async () => {
      const { data, error } = await api.orders.GET("/v1/orders/{id}", { params: { path: { id } } });
      if (error) throw new Error(error.error.message);
      return data;
    },
  });

  const send = useMutation({
    mutationFn: async () => {
      const form = new FormData();
      const ticket = {
        issue: issue!,
        items: ITEM_ISSUES.includes(issue!) ? pickedLines(picks) : [],
        note: note.trim(),
        refund_to: refundTo,
      };
      form.append("ticket", JSON.stringify(ticket));
      photos.forEach((p, n) => {
        // React Native's FormData takes a file as { uri, name, type }.
        form.append("photo", { uri: p.uri, name: `photo-${n + 1}.jpg`, type: p.type } as unknown as Blob);
      });
      const { data, error: body } = await api.orders.POST("/v1/orders/{id}/tickets", {
        params: { path: { id } },
        body: form as never,
        bodySerializer: () => form,
      });
      if (body || !data) throw Object.assign(new Error("ticket"), { body });
      return data;
    },
    onMutate: () => setError(null),
    onSuccess: (tk) => {
      qc.setQueryData<OrderHelp>(["order", id, "help"], (h) => (h ? { ...h, issues: [], ticket: tk } : h));
      void qc.invalidateQueries({ queryKey: ["wallet"] });
    },
    onError: (e: Error & { body?: unknown }) => {
      const code = (e.body as { error?: { code?: string } } | undefined)?.error?.code;
      if (code === "already_reported") void help.refetch();
      setError(t(HELP_ERRORS[code ?? ""] ?? errorKey(e.body)));
    },
  });

  const addPhoto = async (camera: boolean) => {
    setError(null);
    const perm = camera ? await ImagePicker.requestCameraPermissionsAsync() : await ImagePicker.requestMediaLibraryPermissionsAsync();
    if (!perm.granted) {
      setError(t(camera ? "help.needCamera" : "help.needPhotos"));
      return;
    }
    const opts: ImagePicker.ImagePickerOptions = { mediaTypes: ["images"], quality: 0.6 };
    const shot = camera ? await ImagePicker.launchCameraAsync(opts) : await ImagePicker.launchImageLibraryAsync(opts);
    const a = shot.canceled ? null : shot.assets[0];
    if (a) setPhotos((p) => [...p, { uri: a.uri, type: a.mimeType ?? "image/jpeg" }].slice(0, MAX_PHOTOS));
  };

  const back = () => (issue && !help.data?.ticket ? setIssue(null) : router.back());
  const semibold = { fontFamily: fontFamily(locale, "semibold") };

  if (help.isLoading || order.isLoading) {
    return (
      <Screen>
        <ActivityIndicator style={styles.loader} />
      </Screen>
    );
  }
  if (!help.data || !order.data) {
    return (
      <Screen>
        <View style={styles.center}>
          <T>{t("common.error")}</T>
          <Button kind="link" title={t("common.retry")} onPress={() => void help.refetch()} />
        </View>
      </Screen>
    );
  }
  const h = help.data;
  const o = order.data;

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={back} />
        <T variant="muted">{t("order.code", { code: o.code })}</T>

        {h.ticket ? (
          <TicketView ticket={h.ticket} replyHours={h.reply_hours} />
        ) : !issue ? (
          <>
            <T variant="title" accessibilityRole="header">
              {t("help.title")}
            </T>
            {h.complain_until ? (
              <T variant="muted">
                {t("help.until", {
                  time: new Intl.DateTimeFormat(`${locale}-IN`, { weekday: "short", hour: "numeric", minute: "2-digit" }).format(
                    new Date(h.complain_until),
                  ),
                })}
              </T>
            ) : o.status === "delivered" ? (
              <T variant="muted">{t("help.lateHint")}</T>
            ) : null}
            {h.issues.map((k) => (
              <Pressable
                key={k}
                accessibilityRole="button"
                onPress={() => {
                  setIssue(k);
                  setError(null);
                }}
                style={({ pressed }) => [styles.row, pressed && styles.pressed]}
              >
                <View style={styles.flex}>
                  <T style={semibold}>{t(ISSUE_TEXT[k].title)}</T>
                  <T variant="muted">{t(ISSUE_TEXT[k].hint)}</T>
                </View>
                <T variant="muted">›</T>
              </Pressable>
            ))}
            <Button kind="link" title={t("help.open")} onPress={() => router.push({ pathname: "/chat", params: { thread: "support:me" } })} />
          </>
        ) : (
          <>
            <T variant="title" accessibilityRole="header">
              {t(ISSUE_TEXT[issue].title)}
            </T>

            {ITEM_ISSUES.includes(issue) ? (
              <View style={styles.box}>
                <T style={semibold}>{t("help.whichItems")}</T>
                {o.items.map((l) => {
                  const n = l.line_no ? (picks[l.line_no] ?? 0) : 0;
                  const change = (d: number) => l.line_no && setPicks((p) => setPick(p, l.line_no!, n + d, l.quantity));
                  return (
                    <View key={l.line_no ?? l.item_id} style={styles.line}>
                      <VegMark veg={l.is_veg} />
                      <View style={styles.flex}>
                        <T>{l.name}</T>
                        <T variant="muted">{t("help.ordered", { count: l.quantity })}</T>
                      </View>
                      <View style={styles.stepper}>
                        <Pressable
                          accessibilityRole="button"
                          accessibilityLabel={t("help.less", { name: l.name })}
                          disabled={n === 0}
                          onPress={() => change(-1)}
                          style={[styles.stepBtn, n === 0 && styles.dim]}
                        >
                          <T style={semibold}>−</T>
                        </Pressable>
                        <T style={[styles.count, semibold]} accessibilityLiveRegion="polite">
                          {n}
                        </T>
                        <Pressable
                          accessibilityRole="button"
                          accessibilityLabel={t("help.more", { name: l.name })}
                          disabled={n >= l.quantity}
                          onPress={() => change(1)}
                          style={[styles.stepBtn, n >= l.quantity && styles.dim]}
                        >
                          <T style={semibold}>+</T>
                        </Pressable>
                      </View>
                    </View>
                  );
                })}
                {pickedLines(picks).length ? (
                  <T variant="muted">{t("help.worth", { amount: formatMoney(locale, pickedValue(o, picks)) })}</T>
                ) : null}
              </View>
            ) : null}

            {h.photo_issues.includes(issue) ? (
              <View style={styles.box}>
                <T style={semibold}>{t("help.photoTitle")}</T>
                <T variant="muted">{t("help.photoHint")}</T>
                <View style={styles.photos}>
                  {photos.map((p, n) => (
                    <Pressable
                      key={p.uri}
                      accessibilityRole="button"
                      accessibilityLabel={t("help.removePhoto", { n: n + 1 })}
                      onPress={() => setPhotos((all) => all.filter((x) => x.uri !== p.uri))}
                    >
                      <Image source={{ uri: p.uri }} style={styles.thumb} />
                      <T variant="muted" style={styles.remove}>
                        {t("help.remove")}
                      </T>
                    </Pressable>
                  ))}
                </View>
                {photos.length < MAX_PHOTOS ? (
                  <View style={styles.contact}>
                    <View style={styles.flex}>
                      <Button title={t("help.takePhoto")} onPress={() => void addPhoto(true)} />
                    </View>
                    <View style={styles.flex}>
                      <Button kind="link" title={t("help.choosePhoto")} onPress={() => void addPhoto(false)} />
                    </View>
                  </View>
                ) : null}
              </View>
            ) : null}

            <View style={styles.box}>
              <T style={semibold}>{issue === "payment" || issue === "other" ? t("help.noteNeeded") : t("help.noteOptional")}</T>
              <TextInput
                value={note}
                onChangeText={setNote}
                multiline
                maxLength={1000}
                placeholder={t("help.notePlaceholder")}
                placeholderTextColor={colors.textMuted}
                accessibilityLabel={t("help.noteOptional")}
                style={[styles.input, { fontFamily: fontFamily(locale) }]}
              />
            </View>

            {canRefundToSource(o) && issue !== "payment" && issue !== "other" ? (
              <View style={styles.box}>
                <T style={semibold}>{t("help.refundTo")}</T>
                {(["wallet", "source"] as const).map((k) => (
                  <Pressable
                    key={k}
                    accessibilityRole="radio"
                    accessibilityState={{ checked: refundTo === k }}
                    onPress={() => setRefundTo(k)}
                    style={styles.radioRow}
                  >
                    <View style={[styles.radio, refundTo === k && styles.radioOn]} />
                    <View style={styles.flex}>
                      <T>{t(k === "wallet" ? "help.toWallet" : "help.toSource")}</T>
                      <T variant="muted">{t(k === "wallet" ? "help.toWalletHint" : "help.toSourceHint")}</T>
                    </View>
                  </Pressable>
                ))}
              </View>
            ) : null}

            {error ? (
              <T variant="error" accessibilityLiveRegion="assertive">
                {error}
              </T>
            ) : null}
          </>
        )}
      </ScrollView>
      {issue && !h.ticket ? (
        <View style={styles.footer}>
          {(() => {
            const need = missingStep(issue, picks, photos.length, note, h.photo_issues);
            return (
              <>
                {need ? <T variant="muted">{t(need)}</T> : null}
                <Button title={t("help.send")} disabled={!!need} loading={send.isPending} onPress={() => send.mutate()} />
              </>
            );
          })()}
        </View>
      ) : null}
    </Screen>
  );
}

const HELP_ERRORS: Record<string, Parameters<ReturnType<typeof useI18n>["t"]>[0]> = {
  too_late: "help.tooLate",
  photo_needed: "help.needPhoto",
  pick_items: "help.needItems",
  bad_photo: "help.badPhoto",
  already_reported: "help.already",
};

function TicketView({ ticket: tk, replyHours }: { ticket: Ticket; replyHours: number }) {
  const { t, locale } = useI18n();
  const state = ticketState(tk);
  const semibold = { fontFamily: fontFamily(locale, "semibold") };
  return (
    <>
      <View style={[styles.banner, state.tone === "good" ? styles.good : state.tone === "wait" ? styles.wait : styles.plain]}>
        <T variant="title" accessibilityRole="header" accessibilityLiveRegion="polite">
          {t(state.key)}
        </T>
        {tk.status === "resolved" && tk.refund_paise > 0 ? (
          <T style={semibold}>
            {t(tk.refund_to === "source" ? "help.refundSource" : "help.refundWallet", { amount: formatMoney(locale, tk.refund_paise) })}
          </T>
        ) : tk.status === "open" ? (
          <T>{t("help.replyWithin", { hours: replyHours })}</T>
        ) : null}
        {tk.resolution_note && tk.resolution_note !== "Refunded automatically." ? <T>{tk.resolution_note}</T> : null}
      </View>
      <View style={styles.box}>
        <T style={semibold}>{t(ISSUE_TEXT[tk.issue].title)}</T>
        {tk.items.map((i) => (
          <T key={i.line_no}>
            {i.quantity} × {i.name}
          </T>
        ))}
        {tk.note ? <T variant="muted">“{tk.note}”</T> : null}
        {tk.photos ? <T variant="muted">{t("help.photosSent", { count: tk.photos })}</T> : null}
      </View>
      {tk.status === "resolved" && tk.refund_to !== "source" && tk.refund_paise > 0 ? (
        <Button kind="link" title={t("help.seeWallet")} onPress={() => router.push("/wallet")} />
      ) : null}
      <Button kind="link" title={t("help.open")} onPress={() => router.push({ pathname: "/chat", params: { thread: "support:me" } })} />
    </>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  loader: { marginTop: space.xl },
  center: { alignItems: "center", marginTop: space.xl, gap: space.sm },
  body: { gap: space.md, padding: space.md, paddingBottom: space.xl },
  row: {
    flexDirection: "row",
    alignItems: "center",
    gap: space.sm,
    minHeight: touch,
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: radius.md,
    padding: space.md,
  },
  pressed: { backgroundColor: colors.surface },
  box: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.md, padding: space.md, gap: space.sm },
  line: { flexDirection: "row", alignItems: "center", gap: space.sm, minHeight: touch },
  stepper: { flexDirection: "row", alignItems: "center", gap: space.xs },
  stepBtn: {
    width: 44,
    height: 44,
    borderRadius: 22,
    borderWidth: 1,
    borderColor: colors.brand,
    alignItems: "center",
    justifyContent: "center",
  },
  count: { minWidth: 24, textAlign: "center", fontSize: fontSize.lg },
  dim: { opacity: 0.35 },
  photos: { flexDirection: "row", gap: space.sm, flexWrap: "wrap" },
  thumb: { width: 88, height: 88, borderRadius: radius.sm, backgroundColor: colors.surface },
  remove: { textAlign: "center" },
  contact: { flexDirection: "row", gap: space.sm, alignItems: "center" },
  input: {
    minHeight: 96,
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: radius.sm,
    padding: space.sm,
    fontSize: fontSize.md,
    color: colors.text,
    textAlignVertical: "top",
  },
  radioRow: { flexDirection: "row", alignItems: "center", gap: space.sm, minHeight: touch },
  radio: { width: 22, height: 22, borderRadius: 11, borderWidth: 2, borderColor: colors.border },
  radioOn: { borderColor: colors.brand, backgroundColor: colors.brand },
  banner: { borderRadius: radius.md, padding: space.md, gap: space.xs },
  good: { backgroundColor: "#E7F5EC" },
  wait: { backgroundColor: "#FFF4E5" },
  plain: { backgroundColor: colors.surface },
  footer: { padding: space.md, gap: space.xs, alignItems: "stretch" },
});
