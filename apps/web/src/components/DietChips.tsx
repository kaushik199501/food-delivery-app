"use client";

import type { DietFilter } from "@fd/api-client";
import { DIETS, toggleDiet } from "@fd/customer-core/diet";
import type { MessageKey } from "@fd/i18n/format";

import { useI18n } from "@/lib/i18n";

import { VegMark } from "./ui";

/** Healthy and diet filters. Several can be on; a dish must fit all of them. */
export function DietChips({ value, onChange, choices = DIETS }: { value: DietFilter[]; onChange: (v: DietFilter[]) => void; choices?: DietFilter[] }) {
  const { t } = useI18n();
  return (
    <div className="filters" role="group" aria-label={t("diet.title")}>
      {choices.map((d) => (
        <button key={d} type="button" className="chip" aria-pressed={value.includes(d)} onClick={() => onChange(toggleDiet(value, d))}>
          {d === "veg" ? <VegMark veg /> : null} {t(`diet.${d}` as MessageKey)}
        </button>
      ))}
    </div>
  );
}
