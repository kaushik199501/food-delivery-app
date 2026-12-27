import { StyleSheet, View } from "react-native";

import { LanguagePicker } from "@/components/LanguagePicker";
import { Button, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { logout, useSession } from "@/lib/session";
import { space } from "@/lib/theme";

/** Placeholder home; the restaurant list arrives with issue #5. */
export default function Home() {
  const { t } = useI18n();
  const name = useSession((s) => s.tokens?.user.full_name ?? "");
  return (
    <Screen>
      <View style={styles.top}>
        <LanguagePicker />
      </View>
      <View style={styles.body}>
        <T variant="title" accessibilityRole="header">
          {t("home.greeting", { name: name.split(" ")[0] ?? name })}
        </T>
        <T variant="muted">{t("home.comingSoon")}</T>
      </View>
      <Button kind="link" title={t("auth.logout")} onPress={logout} />
    </Screen>
  );
}

const styles = StyleSheet.create({
  top: { paddingTop: space.md, alignItems: "flex-end" },
  body: { flex: 1, justifyContent: "center", gap: space.sm },
});
