import { router } from "expo-router";
import { useState } from "react";
import { KeyboardAvoidingView, Platform, StyleSheet, View } from "react-native";

import { LanguagePicker } from "@/components/LanguagePicker";
import { Button, Field, Screen, T } from "@/components/ui";
import { errorKey } from "@fd/customer-core/errors";
import { useI18n } from "@/lib/i18n";
import { api } from "@/lib/session";
import { colors, space } from "@/lib/theme";
import { cleanPhone, formatPhone, isValidPhone } from "@fd/customer-core/validation";

/** Step 1: mobile number. One field, a numeric keypad, and a single button. */
export default function PhoneScreen() {
  const { t } = useI18n();
  const [digits, setDigits] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const valid = isValidPhone(digits);

  async function submit() {
    if (!valid) {
      setError(t("auth.phone.invalid"));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const { response, error: body } = await api.identity.POST("/v1/auth/otp/request", {
        body: { phone: digits, app: "customer" },
      });
      // "resend_too_soon" means a code is already on its way: go to the next step anyway.
      if (response.ok || (body as { error?: { code?: string } })?.error?.code === "resend_too_soon") {
        router.push({ pathname: "/(auth)/otp", params: { phone: digits } });
      } else {
        setError(t(errorKey(body)));
      }
    } catch {
      setError(t("common.offline"));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Screen>
      <KeyboardAvoidingView style={styles.flex} behavior={Platform.OS === "ios" ? "padding" : undefined}>
        <View style={styles.top}>
          <LanguagePicker />
        </View>
        <View style={styles.body}>
          <T variant="title" accessibilityRole="header">
            {t("auth.phone.title")}
          </T>
          <T variant="muted">{t("auth.welcome")}</T>
          <View style={styles.row}>
            <View style={styles.prefix}>
              <T>+91</T>
            </View>
            <View style={styles.flex}>
              <Field
                label={t("auth.phone.hint")}
                value={formatPhone(digits)}
                onChangeText={(v) => {
                  setDigits(cleanPhone(v));
                  setError(null);
                }}
                keyboardType="phone-pad"
                textContentType="telephoneNumber"
                autoComplete="tel"
                autoFocus
                maxLength={11}
                returnKeyType="done"
                onSubmitEditing={submit}
                error={error}
              />
            </View>
          </View>
        </View>
        <View style={styles.footer}>
          <Button title={t("common.continue")} onPress={submit} loading={busy} disabled={!valid} />
          <T variant="muted" style={styles.center}>
            {t("auth.signup.terms")}
          </T>
        </View>
      </KeyboardAvoidingView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  top: { paddingTop: space.md, alignItems: "flex-end" },
  body: { flex: 1, justifyContent: "center", gap: space.md },
  row: { flexDirection: "row", gap: space.sm, alignItems: "flex-end" },
  prefix: {
    minHeight: 52,
    justifyContent: "center",
    paddingHorizontal: space.md,
    borderRadius: 12,
    backgroundColor: colors.surface,
    marginBottom: 0,
  },
  footer: { gap: space.sm, paddingBottom: space.md },
  center: { textAlign: "center" },
});
