import { router, useLocalSearchParams } from "expo-router";
import { useRef, useState } from "react";
import { ActivityIndicator, FlatList, KeyboardAvoidingView, Platform, Pressable, StyleSheet, TextInput, View } from "react-native";

import { Button, Screen, T } from "@/components/ui";
import { useChat } from "@/lib/chat";
import { useI18n } from "@/lib/i18n";
import type { Shown } from "@/lib/messages";
import { colors, fontFamily, fontSize, radius, space, touch } from "@/lib/theme";

/** A conversation with the customer (order:<id>) or with our support team (support:me). */
export default function ChatScreen() {
  const { thread = "support:me" } = useLocalSearchParams<{ thread: string }>();
  const { t, locale } = useI18n();
  const { messages, info, error, loading, send } = useChat(thread);
  const [text, setText] = useState("");
  const list = useRef<FlatList<Shown>>(null);
  const support = thread.startsWith("support:");
  const time = new Intl.DateTimeFormat(locale, { hour: "numeric", minute: "2-digit" });

  const submit = () => {
    const body = text.trim();
    if (!body) return;
    setText("");
    void send(body);
  };

  return (
    <Screen>
      <KeyboardAvoidingView style={styles.flex} behavior={Platform.OS === "ios" ? "padding" : undefined}>
        <View style={styles.head}>
          <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => (router.canGoBack() ? router.back() : router.replace("/"))} />
          <T variant="title">{support ? t("chat.supportTitle") : t("chat.customerTitle")}</T>
          <T variant="muted">{support ? t("chat.supportHint") : t("chat.customerHint")}</T>
        </View>
        {loading ? (
          <ActivityIndicator style={styles.loader} />
        ) : error === "forbidden" || error === "not_found" ? (
          <T variant="error">{t("chat.unavailable")}</T>
        ) : (
          <FlatList
            ref={list}
            data={messages}
            keyExtractor={(m) => String(m.id)}
            onContentSizeChange={() => list.current?.scrollToEnd({ animated: false })}
            contentContainerStyle={styles.list}
            ListEmptyComponent={<T variant="muted">{support ? t("chat.supportEmpty") : t("chat.customerEmpty")}</T>}
            renderItem={({ item: m }) => (
              <View style={[styles.bubble, m.mine ? styles.mine : styles.theirs]}>
                {!m.mine ? <T variant="muted">{t(m.sender_role === "support" ? "chat.fromSupport" : "chat.fromCustomer")}</T> : null}
                <T>{m.body}</T>
                {m.failed ? (
                  <Pressable accessibilityRole="button" onPress={() => void send(m.body, m.id)} hitSlop={8}>
                    <T variant="error">{t("chat.failed")}</T>
                  </Pressable>
                ) : (
                  <T variant="muted" style={styles.time}>
                    {m.pending ? t("chat.sending") : time.format(new Date(m.at))}
                  </T>
                )}
              </View>
            )}
          />
        )}
        {info && !info.can_write ? (
          <T variant="muted" style={styles.closed}>
            {t("chat.closed")}
          </T>
        ) : (
          <View style={styles.compose}>
            <TextInput
              value={text}
              onChangeText={setText}
              placeholder={t("chat.placeholder")}
              accessibilityLabel={t("chat.placeholder")}
              placeholderTextColor={colors.textMuted}
              maxLength={1000}
              multiline
              maxFontSizeMultiplier={1.6}
              style={[styles.input, { fontFamily: fontFamily(locale) }]}
            />
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={t("chat.send")}
              disabled={!text.trim()}
              onPress={submit}
              style={[styles.send, !text.trim() && styles.off]}
            >
              <T style={styles.sendText}>{t("chat.send")}</T>
            </Pressable>
          </View>
        )}
      </KeyboardAvoidingView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  head: { gap: space.xs, paddingBottom: space.sm },
  loader: { marginTop: space.xl },
  list: { gap: space.sm, paddingVertical: space.md, flexGrow: 1 },
  bubble: { maxWidth: "85%", borderRadius: radius.md, padding: space.sm, gap: 2 },
  mine: { alignSelf: "flex-end", backgroundColor: "#FFF4E5" },
  theirs: { alignSelf: "flex-start", backgroundColor: "#F1F3F5" },
  time: { alignSelf: "flex-end" },
  closed: { textAlign: "center", paddingVertical: space.md },
  compose: { flexDirection: "row", alignItems: "flex-end", gap: space.sm, paddingVertical: space.sm },
  input: {
    flex: 1,
    minHeight: touch,
    maxHeight: 140,
    borderWidth: 1.5,
    borderColor: colors.border,
    borderRadius: radius.md,
    paddingHorizontal: space.md,
    paddingVertical: space.sm,
    fontSize: fontSize.md,
    color: colors.text,
  },
  send: { minHeight: touch, borderRadius: radius.md, backgroundColor: colors.brand, justifyContent: "center", paddingHorizontal: space.md },
  sendText: { color: "#fff" },
  off: { opacity: 0.45 },
});
