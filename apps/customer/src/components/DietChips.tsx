import type { DietFilter } from "@fd/api-client";
import { DIETS, toggleDiet } from "@fd/customer-core/diet";
import type { MessageKey } from "@fd/i18n";
import { ScrollView } from "react-native";

import { useI18n } from "@/lib/i18n";
import { space } from "@/lib/theme";

import { Chip } from "./Chip";

/** Healthy and diet filters. Several can be on; a dish must fit all of them. */
export function DietChips({ value, onChange, choices = DIETS }: { value: DietFilter[]; onChange: (v: DietFilter[]) => void; choices?: DietFilter[] }) {
  const { t } = useI18n();
  return (
    <ScrollView
      horizontal
      showsHorizontalScrollIndicator={false}
      keyboardShouldPersistTaps="handled"
      accessibilityLabel={t("diet.title")}
      style={{ flexGrow: 0 }}
      contentContainerStyle={{ gap: space.sm, paddingVertical: space.xs }}
    >
      {choices.map((d) => (
        <Chip key={d} label={t(`diet.${d}` as MessageKey)} on={value.includes(d)} veg={d === "veg"} onPress={() => onChange(toggleDiet(value, d))} />
      ))}
    </ScrollView>
  );
}
