import { isSaved, type SavedKind } from "@fd/customer-core/favourites";
import { Pressable, StyleSheet } from "react-native";

import { T } from "@/components/ui";
import { useFavourites, useSetSaved } from "@/lib/favourites";
import { useI18n } from "@/lib/i18n";
import { colors, touch } from "@/lib/theme";

/** Saves a restaurant or dish; fills the moment it's tapped. */
export function Heart({ kind, id, name }: { kind: SavedKind; id: string; name: string }) {
  const { t } = useI18n();
  const on = isSaved(useFavourites().data, kind, id);
  const { mutate } = useSetSaved();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={t("fav.save", { name })}
      accessibilityState={{ selected: on }}
      onPress={() => mutate({ kind, id, on: !on })}
      style={styles.box}
    >
      <T style={[styles.heart, on && styles.on]}>{on ? "♥" : "♡"}</T>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  box: { width: touch, height: touch, alignItems: "center", justifyContent: "center" },
  heart: { fontSize: 26, lineHeight: 32, color: colors.textMuted },
  on: { color: colors.brand },
});
