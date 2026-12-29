import type { DietFilter, MenuItem } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";

/** Healthy and diet filters, in the order the chips show. */
export const DIETS: DietFilter[] = ["veg", "vegan", "jain", "no_onion_garlic", "high_protein", "low_oil", "light"];

/** "Light" is at most this many kcal in a serving; the server uses the same number. */
export const LIGHT_KCAL = 500;

type Dish = Pick<MenuItem, "is_veg" | "calories" | "protein_g" | "diet_tags">;

const fits = (d: Dish, diet: DietFilter) =>
  diet === "veg" ? d.is_veg : diet === "light" ? d.calories !== null && d.calories <= LIGHT_KCAL : d.diet_tags.includes(diet);

/** Whether a dish fits every chosen filter. */
export const fitsAll = (d: Dish, diets: DietFilter[]) => diets.every((x) => fits(d, x));

/** The filters worth offering on a menu: those that keep some dishes and drop others. */
export const usefulDiets = (dishes: Dish[]) => DIETS.filter((x) => dishes.some((d) => fits(d, x)) && dishes.some((d) => !fits(d, x)));

export const toggleDiet = (list: DietFilter[], d: DietFilter) => (list.includes(d) ? list.filter((x) => x !== d) : [...list, d]);

/** The query parameter, always in the same order so that equal choices share a cache entry. */
export const dietParam = (list: DietFilter[]) => DIETS.filter((d) => list.includes(d)).join(",");

/** From an address; unknown words are dropped. */
export const parseDiets = (s: string | null | undefined) => DIETS.filter((d) => (s ?? "").split(",").includes(d));

/** What to say about a dish: "320 kcal", "22 g protein", "Jain". */
export function dietFacts(t: (k: MessageKey, p?: Record<string, string | number>) => string, d: Dish): string[] {
  return [
    ...(d.calories !== null ? [t("diet.kcal", { count: d.calories })] : []),
    ...(d.protein_g ? [t("diet.protein", { count: d.protein_g })] : []),
    // Jain food never has onion or garlic, so saying both is noise.
    ...d.diet_tags.filter((x) => x !== "no_onion_garlic" || !d.diet_tags.includes("jain")).map((x) => t(`diet.${x}` as MessageKey)),
  ];
}
