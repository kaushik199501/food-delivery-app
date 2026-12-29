import { router, useLocalSearchParams } from "expo-router";
import { type ComponentRef, useEffect, useRef, useState } from "react";
import { StyleSheet, TextInput, View } from "react-native";

import { Button, Screen, T } from "@/components/ui";
import { errorKey } from "@fd/customer-core/errors";
import { useI18n } from "@/lib/i18n";
import { api, useSession } from "@/lib/session";
import { colors, fontFamily, radius, space, touch } from "@/lib/theme";
import { formatPhone } from "@fd/customer-core/validation";

const LENGTH = 6;
const RESEND_SECONDS = 30;

/** Step 2: the 6-digit code. Verifies by itself as soon as six digits are in (also from SMS autofill). */
export default function OtpScreen() {
  const { t, locale } = useI18n();
  const { phone = "" } = useLocalSearchParams<{ phone: string }>();
  const setTokens = useSession((s) => s.setTokens);
  const [code, setCode] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [wait, setWait] = useState(RESEND_SECONDS);
  const input = useRef<ComponentRef<typeof TextInput>>(null);

  useEffect(() => {
    if (wait <= 0) return;
    const id = setTimeout(() => setWait((w) => w - 1), 1000);
    return () => clearTimeout(id);
  }, [wait]);

  async function verify(value: string) {
    setBusy(true);
    setError(null);
    try {
      const { data, error: body } = await api.identity.POST("/v1/auth/otp/verify", {
        body: { phone, code: value, app: "customer" },
      });
      if (data?.status === "ok" && data.tokens) {
        await setTokens(data.tokens); // the root layout switches to the app
      } else if (data?.status === "signup_required" && data.signup_token) {
        router.replace({ pathname: "/(auth)/signup", params: { token: data.signup_token } });
      } else {
        setError(t(errorKey(body)));
        setCode("");
        input.current?.focus();
      }
    } catch {
      setError(t("common.offline"));
    } finally {
      setBusy(false);
    }
  }

  async function resend() {
    setWait(RESEND_SECONDS);
    setError(null);
    const { error: body } = await api.identity.POST("/v1/auth/otp/request", { body: { phone, app: "customer" } });
    if (body) setError(t(errorKey(body)));
  }

  return (
    <Screen>
      <View style={styles.body}>
        <T variant="title" accessibilityRole="header">
          {t("auth.otp.title", { phone: `+91 ${formatPhone(phone)}` })}
        </T>
        <Button kind="link" title={t("auth.otp.changeNumber")} onPress={() => router.back()} />

        {/* One real input behind six boxes: paste and SMS autofill just work. */}
        <View>
          <View style={styles.boxes} pointerEvents="none">
            {Array.from({ length: LENGTH }, (_, i) => (
              <View key={i} style={[styles.box, i === code.length && styles.boxActive, error ? styles.boxError : null]}>
                <T style={[styles.digit, { fontFamily: fontFamily(locale, "semibold") }]}>{code[i] ?? ""}</T>
              </View>
            ))}
          </View>
          <TextInput
            ref={input}
            value={code}
            onChangeText={(v) => {
              const digits = v.replace(/\D/g, "").slice(0, LENGTH);
              setCode(digits);
              setError(null);
              if (digits.length === LENGTH) verify(digits);
            }}
            keyboardType="number-pad"
            textContentType="oneTimeCode"
            autoComplete="sms-otp"
            autoFocus
            maxLength={LENGTH}
            caretHidden
            accessibilityLabel={t("auth.otp.title", { phone })}
            style={styles.hiddenInput}
          />
        </View>
        {error ? (
          <T variant="error" accessibilityLiveRegion="polite">
            {error}
          </T>
        ) : null}

        {wait > 0 ? (
          <T variant="muted">{t("auth.otp.resendIn", { seconds: wait })}</T>
        ) : (
          <Button kind="link" title={t("auth.otp.resend")} onPress={resend} />
        )}
      </View>
      <View style={styles.footer}>
        <Button
          title={t("common.continue")}
          loading={busy}
          disabled={code.length !== LENGTH}
          onPress={() => verify(code)}
        />
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  body: { flex: 1, justifyContent: "center", gap: space.md },
  boxes: { flexDirection: "row", justifyContent: "space-between" },
  box: {
    width: 48,
    height: touch + 8,
    borderWidth: 1.5,
    borderColor: colors.border,
    borderRadius: radius.md,
    alignItems: "center",
    justifyContent: "center",
  },
  boxActive: { borderColor: colors.text },
  boxError: { borderColor: colors.error },
  digit: { fontSize: 24 },
  hiddenInput: { position: "absolute", inset: 0, opacity: 0.01, fontSize: 1 },
  footer: { paddingBottom: space.md },
});
