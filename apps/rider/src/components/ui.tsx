import type { ReactNode } from "react";
import {
  ActivityIndicator,
  Pressable,
  type PressableProps,
  StyleSheet,
  Text,
  type TextProps,
  TextInput,
  type TextInputProps,
  View,
} from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";

import { useI18n } from "@/lib/i18n";
import { colors, fontFamily, fontSize, radius, space, touch } from "@/lib/theme";

export function Screen({ children }: { children: ReactNode }) {
  return (
    <SafeAreaView style={styles.screen} edges={["top", "bottom"]}>
      {children}
    </SafeAreaView>
  );
}

type Variant = "title" | "body" | "muted" | "error";

/** Text in the bundled font for the current language. */
export function T({ variant = "body", style, ...rest }: TextProps & { variant?: Variant }) {
  const { locale } = useI18n();
  return (
    <Text
      {...rest}
      maxFontSizeMultiplier={1.6}
      style={[styles[variant], { fontFamily: fontFamily(locale, variant === "title" ? "semibold" : "regular") }, style]}
    />
  );
}

export function Button({
  title,
  loading,
  disabled,
  kind = "primary",
  ...rest
}: PressableProps & { title: string; loading?: boolean; kind?: "primary" | "outline" | "link" }) {
  const { locale } = useI18n();
  const off = disabled || loading;
  if (kind === "link") {
    return (
      <Pressable accessibilityRole="button" hitSlop={12} disabled={off} {...rest} style={styles.link}>
        <Text style={[styles.linkText, { fontFamily: fontFamily(locale, "semibold") }, off && styles.dim]}>{title}</Text>
      </Pressable>
    );
  }
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ disabled: !!off, busy: !!loading }}
      disabled={off}
      {...rest}
      style={({ pressed }) => [
        styles.button,
        kind === "outline" && styles.outline,
        pressed && (kind === "outline" ? styles.outlinePressed : styles.pressed),
        off && styles.buttonOff,
      ]}
    >
      {loading ? (
        <ActivityIndicator color={kind === "outline" ? colors.brand : "#fff"} />
      ) : (
        <Text style={[styles.buttonText, kind === "outline" && styles.outlineText, { fontFamily: fontFamily(locale, "semibold") }]}>{title}</Text>
      )}
    </Pressable>
  );
}

/** A white panel with a border, for grouping one thing on a screen. */
export function Card({ children, accent }: { children: ReactNode; accent?: boolean }) {
  return <View style={[styles.card, accent && styles.cardAccent]}>{children}</View>;
}

export function Field({ label, error, ...rest }: TextInputProps & { label: string; error?: string | null }) {
  const { locale } = useI18n();
  return (
    <View style={styles.field}>
      <T variant="muted">{label}</T>
      <TextInput
        accessibilityLabel={label}
        placeholderTextColor={colors.textMuted}
        maxFontSizeMultiplier={1.6}
        {...rest}
        style={[styles.input, { fontFamily: fontFamily(locale) }, error ? styles.inputError : null, rest.style]}
      />
      {error ? (
        <T variant="error" accessibilityLiveRegion="polite">
          {error}
        </T>
      ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { flex: 1, backgroundColor: colors.background, paddingHorizontal: space.lg },
  title: { fontSize: fontSize.xl, color: colors.text, lineHeight: fontSize.xl * 1.35 },
  body: { fontSize: fontSize.md, color: colors.text, lineHeight: fontSize.md * 1.5 },
  muted: { fontSize: fontSize.sm, color: colors.textMuted, lineHeight: fontSize.sm * 1.5 },
  error: { fontSize: fontSize.sm, color: colors.error, lineHeight: fontSize.sm * 1.5 },
  button: {
    minHeight: touch,
    borderRadius: radius.md,
    backgroundColor: colors.brand,
    alignItems: "center",
    justifyContent: "center",
    paddingHorizontal: space.lg,
  },
  pressed: { backgroundColor: colors.brandDark },
  buttonOff: { opacity: 0.45 },
  buttonText: { color: "#fff", fontSize: fontSize.md },
  outline: { backgroundColor: colors.background, borderWidth: 1.5, borderColor: colors.border },
  outlinePressed: { backgroundColor: colors.surface },
  outlineText: { color: colors.text },
  card: { borderWidth: 1, borderColor: colors.border, borderRadius: radius.lg, padding: space.md, gap: space.sm, backgroundColor: colors.background },
  cardAccent: { borderColor: colors.brand, borderWidth: 2 },
  link: { minHeight: touch, justifyContent: "center", alignSelf: "flex-start" },
  linkText: { color: colors.brand, fontSize: fontSize.md },
  dim: { opacity: 0.45 },
  field: { gap: space.xs },
  input: {
    minHeight: touch,
    borderWidth: 1.5,
    borderColor: colors.border,
    borderRadius: radius.md,
    paddingHorizontal: space.md,
    fontSize: fontSize.lg,
    color: colors.text,
  },
  inputError: { borderColor: colors.error },
});
