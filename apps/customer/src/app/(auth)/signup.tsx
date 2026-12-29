import DateTimePicker from "@react-native-community/datetimepicker";
import { useLocalSearchParams } from "expo-router";
import { useState } from "react";
import { Pressable, ScrollView, StyleSheet, View } from "react-native";

import { Button, Field, Screen, T } from "@/components/ui";
import { errorKey } from "@fd/customer-core/errors";
import { useI18n } from "@/lib/i18n";
import { api, useSession } from "@/lib/session";
import { colors, radius, space, touch } from "@/lib/theme";
import { ageOn, MIN_AGE, toISODate } from "@fd/customer-core/validation";

/** Step 3 (new customers only): name and date of birth. Under-18s can't continue. */
export default function SignupScreen() {
  const { t, locale } = useI18n();
  const { token = "" } = useLocalSearchParams<{ token: string }>();
  const setTokens = useSession((s) => s.setTokens);
  const [name, setName] = useState("");
  const [dob, setDob] = useState<Date | null>(null);
  const [picking, setPicking] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const today = new Date();
  const underage = dob !== null && ageOn(dob, today) < MIN_AGE;
  const canSubmit = name.trim().length > 0 && dob !== null && !underage;

  async function submit() {
    if (!dob) return;
    setBusy(true);
    setError(null);
    try {
      const { data, error: body } = await api.identity.POST("/v1/auth/signup", {
        body: { signup_token: token, full_name: name.trim(), date_of_birth: toISODate(dob) },
      });
      if (data?.tokens) await setTokens(data.tokens);
      else setError(t(errorKey(body)));
    } catch {
      setError(t("common.offline"));
    } finally {
      setBusy(false);
    }
  }

  const dobLabel = dob
    ? new Intl.DateTimeFormat(`${locale}-IN`, { day: "numeric", month: "long", year: "numeric" }).format(dob)
    : t("auth.signup.dobHint");

  return (
    <Screen>
      <ScrollView contentContainerStyle={styles.body} keyboardShouldPersistTaps="handled">
        <T variant="title" accessibilityRole="header">
          {t("auth.signup.title")}
        </T>
        <Field
          label={t("auth.signup.name")}
          placeholder={t("auth.signup.namePlaceholder")}
          value={name}
          onChangeText={setName}
          autoCapitalize="words"
          autoComplete="name"
          textContentType="name"
          maxLength={80}
          autoFocus
        />
        <View style={styles.field}>
          <T variant="muted">{t("auth.signup.dob")}</T>
          <Pressable
            accessibilityRole="button"
            accessibilityLabel={t("auth.signup.dob")}
            onPress={() => setPicking(true)}
            style={[styles.dob, underage && styles.dobError]}
          >
            <T style={!dob && styles.placeholder}>{dobLabel}</T>
          </Pressable>
          {underage ? <T variant="error">{t("auth.signup.underage")}</T> : null}
        </View>
        {picking ? (
          <DateTimePicker
            value={dob ?? new Date(today.getFullYear() - 25, 0, 1)}
            mode="date"
            maximumDate={today}
            minimumDate={new Date(1900, 0, 1)}
            onChange={(event, d) => {
              setPicking(false);
              if (event.type === "set" && d) setDob(d);
            }}
          />
        ) : null}
        {error ? <T variant="error">{error}</T> : null}
      </ScrollView>
      <View style={styles.footer}>
        <Button title={t("common.continue")} onPress={submit} loading={busy} disabled={!canSubmit} />
        <T variant="muted" style={styles.center}>
          {t("auth.signup.terms")}
        </T>
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  body: { flexGrow: 1, justifyContent: "center", gap: space.lg, paddingVertical: space.lg },
  field: { gap: space.xs },
  dob: {
    minHeight: touch,
    borderWidth: 1.5,
    borderColor: colors.border,
    borderRadius: radius.md,
    paddingHorizontal: space.md,
    justifyContent: "center",
  },
  dobError: { borderColor: colors.error },
  placeholder: { color: colors.textMuted },
  footer: { gap: space.sm, paddingBottom: space.md },
  center: { textAlign: "center" },
});
