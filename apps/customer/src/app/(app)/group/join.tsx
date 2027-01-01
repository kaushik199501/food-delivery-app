import { groupCode } from "@fd/customer-core/group";
import { router } from "expo-router";
import { useState } from "react";
import { ScrollView } from "react-native";

import { Button, Field, Screen, T } from "@/components/ui";
import { useI18n } from "@/lib/i18n";
import { space } from "@/lib/theme";

/** For a link that arrived in a chat: paste it here to join in the app. */
export default function JoinGroup() {
  const { t } = useI18n();
  const [text, setText] = useState("");
  const [wrong, setWrong] = useState(false);
  function go() {
    const code = groupCode(text);
    if (code) router.replace({ pathname: "/group/[code]", params: { code } });
    else setWrong(true);
  }
  return (
    <Screen>
      <ScrollView contentContainerStyle={{ gap: space.md }} keyboardShouldPersistTaps="handled">
        <Button kind="link" title={`‹ ${t("common.back")}`} onPress={() => router.back()} />
        <T variant="title" accessibilityRole="header">
          {t("group.haveLink")}
        </T>
        <Field
          label={t("group.pasteLink")}
          value={text}
          onChangeText={(v) => {
            setText(v);
            setWrong(false);
          }}
          autoCapitalize="none"
          autoCorrect={false}
          returnKeyType="go"
          onSubmitEditing={go}
          error={wrong ? t("group.badLink") : null}
        />
        <Button title={t("common.continue")} disabled={!text.trim()} onPress={go} />
      </ScrollView>
    </Screen>
  );
}
