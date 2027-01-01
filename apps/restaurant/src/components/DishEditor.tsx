"use client";

import type { MenuCategory, MenuItem } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useEffect, useRef, useState, type ReactNode } from "react";

import { useI18n } from "@/lib/i18n";
import { ALLERGENS, DIET_TAGS, type DishForm, emptyDish, fromItem, localProblems, move, toInput } from "@/lib/menuEditor";
import { useSession } from "@/lib/session";

const MAX_PHOTO = 10 * 1024 * 1024;

type Problems = Record<string, string>;

/**
 * Side panel to add or change one dish: basics, food marks, serving time,
 * sizes, add-ons and photo. Problems show next to the field they belong to,
 * in plain words; nothing is lost when the server refuses a save.
 */
export function DishEditor({
  restaurantId,
  categories,
  item,
  categoryId,
  onClose,
  onSaved,
}: {
  restaurantId: string;
  categories: MenuCategory[];
  item: MenuItem | null; // null = new dish
  categoryId: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { api } = useSession();
  const { t } = useI18n();
  const ref = useRef<HTMLDialogElement>(null);
  const [form, setForm] = useState<DishForm>(() => (item ? fromItem(item, categoryId) : emptyDish(categoryId)));
  const [problems, setProblems] = useState<Problems>({});
  const [saving, setSaving] = useState(false);
  const [failed, setFailed] = useState(false);
  const [photo, setPhoto] = useState(item?.image_url ?? "");
  const [photoBusy, setPhotoBusy] = useState(false);
  const [photoErr, setPhotoErr] = useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);

  useEffect(() => {
    ref.current?.showModal();
  }, []);

  const set = (patch: Partial<DishForm>) => setForm((f) => ({ ...f, ...patch }));
  const err = (key: string) => problems[key] && <Problem code={problems[key]!} />;

  async function save() {
    const local = localProblems(form);
    setProblems(local);
    setFailed(false);
    if (Object.keys(local).length) return;
    setSaving(true);
    try {
      const body = toInput(form);
      const res = item
        ? await api.catalog.PUT("/v1/restaurants/{id}/items/{itemID}", { params: { path: { id: restaurantId, itemID: item.id } }, body })
        : await api.catalog.POST("/v1/restaurants/{id}/items", { params: { path: { id: restaurantId } }, body });
      if (res.error) {
        if (res.error.error.fields) setProblems(res.error.error.fields);
        else setFailed(true);
        return;
      }
      onSaved();
      onClose();
    } catch {
      setFailed(true);
    } finally {
      setSaving(false);
    }
  }

  async function uploadPhoto(file: File) {
    if (!item) return;
    setPhotoErr(null);
    if (file.size > MAX_PHOTO) return setPhotoErr(t("menu.err.size"));
    setPhotoBusy(true);
    try {
      const res = await api.raw("catalog", `/v1/restaurants/${restaurantId}/items/${item.id}/photo`, {
        method: "PUT",
        headers: { "Content-Type": file.type || "application/octet-stream" },
        body: file,
      });
      const body = (await res.json()) as { image_url?: string };
      if (!res.ok || !body.image_url) return setPhotoErr(t("menu.err.type"));
      setPhoto(body.image_url);
      onSaved();
    } catch {
      setPhotoErr(t("common.error"));
    } finally {
      setPhotoBusy(false);
    }
  }

  async function removePhoto() {
    if (!item) return;
    const before = photo;
    setPhoto(""); // optimistic
    const res = await api.raw("catalog", `/v1/restaurants/${restaurantId}/items/${item.id}/photo`, { method: "DELETE" }).catch(() => null);
    if (!res?.ok) {
      setPhoto(before);
      setPhotoErr(t("common.error"));
    } else onSaved();
  }

  async function remove() {
    if (!item) return;
    setSaving(true);
    const { error } = await api.catalog.DELETE("/v1/restaurants/{id}/items/{itemID}", { params: { path: { id: restaurantId, itemID: item.id } } });
    setSaving(false);
    if (error) return setFailed(true);
    onSaved();
    onClose();
  }

  const sizes = form.sizes;
  const setSize = (i: number, patch: Partial<DishForm["sizes"][number]>) => set({ sizes: sizes.map((s, j) => (j === i ? { ...s, ...patch } : s)) });
  const groups = form.groups;
  const setGroup = (i: number, patch: Partial<DishForm["groups"][number]>) => set({ groups: groups.map((g, j) => (j === i ? { ...g, ...patch } : g)) });

  return (
    <dialog ref={ref} className="drawer" onClose={onClose} aria-labelledby="dish-title">
      <form
        method="dialog"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <div className="drawer-head">
          <h2 id="dish-title">{item ? t("menu.editDish") : t("menu.newDish")}</h2>
          <button type="button" className="btn btn-small" onClick={onClose} aria-label={t("common.close")}>
            ✕
          </button>
        </div>

        <Field id="d-name" label={t("menu.f.name")} error={err("name")}>
          <input id="d-name" value={form.name} maxLength={80} onChange={(e) => set({ name: e.target.value })} autoFocus />
        </Field>
        <Field id="d-cat" label={t("menu.f.section")} error={err("category_id")}>
          <select id="d-cat" value={form.categoryId} onChange={(e) => set({ categoryId: e.target.value })}>
            {categories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </Field>
        <Field id="d-desc" label={t("menu.f.description")} hint={t("menu.f.descriptionHint")} error={err("description")}>
          <textarea id="d-desc" rows={2} maxLength={300} value={form.description} onChange={(e) => set({ description: e.target.value })} />
        </Field>

        <fieldset className="field">
          <legend>{t("menu.f.type")}</legend>
          <div className="row">
            <label className="check">
              <input type="radio" name="veg" checked={form.isVeg} onChange={() => set({ isVeg: true })} />
              <span className="veg" /> {t("restaurant.veg")}
            </label>
            <label className="check">
              <input type="radio" name="veg" checked={!form.isVeg} onChange={() => set({ isVeg: false })} />
              <span className="veg non" /> {t("restaurant.nonVeg")}
            </label>
            <label className="check">
              <input type="checkbox" checked={form.containsEgg} onChange={(e) => set({ containsEgg: e.target.checked })} />
              🥚 {t("dish.egg")}
            </label>
          </div>
        </fieldset>

        <fieldset className="field">
          <legend>{t("menu.f.spice")}</legend>
          <div className="row">
            {[0, 1, 2, 3].map((n) => (
              <label key={n} className="check">
                <input type="radio" name="spice" checked={form.spice === n} onChange={() => set({ spice: n })} />
                {n === 0 ? t("menu.f.notSpicy") : `${"🌶".repeat(n)} ${t(`dish.spice.${n}` as MessageKey)}`}
              </label>
            ))}
          </div>
        </fieldset>

        <fieldset className="field">
          <legend>{t("menu.f.allergens")}</legend>
          <div className="row">
            {ALLERGENS.map((a) => (
              <label key={a} className="check">
                <input
                  type="checkbox"
                  checked={form.allergens.includes(a)}
                  onChange={(e) => set({ allergens: e.target.checked ? [...form.allergens, a] : form.allergens.filter((x) => x !== a) })}
                />
                {t(`allergen.${a}` as MessageKey)}
              </label>
            ))}
          </div>
          {err("allergens")}
        </fieldset>

        <fieldset className="field">
          <legend>{t("menu.f.diet")}</legend>
          <p className="muted hint">{t("menu.f.dietHint")}</p>
          <div className="row">
            {DIET_TAGS.map((d) => (
              <label key={d} className="check">
                <input type="checkbox" checked={form.diets.includes(d)} onChange={(e) => set({ diets: e.target.checked ? [...form.diets, d] : form.diets.filter((x) => x !== d) })} />
                {t(`diet.${d}` as MessageKey)}
              </label>
            ))}
          </div>
          {err("diet_tags")}
        </fieldset>

        <h3 className="drawer-sub">{t("menu.f.nutrition")}</h3>
        <p className="muted hint">{t("menu.f.nutritionHint")}</p>
        <div className="row">
          <Field id="d-kcal" label={t("menu.f.calories")} error={err("calories")}>
            <input id="d-kcal" inputMode="numeric" value={form.calories} maxLength={4} onChange={(e) => set({ calories: e.target.value })} />
          </Field>
          <Field id="d-protein" label={t("menu.f.protein")} error={err("protein_g")}>
            <input id="d-protein" inputMode="numeric" value={form.protein} maxLength={3} onChange={(e) => set({ protein: e.target.value })} />
          </Field>
        </div>

        <fieldset className="field">
          <legend>{t("menu.f.when")}</legend>
          <label className="check">
            <input type="checkbox" checked={form.limitTime} onChange={(e) => set({ limitTime: e.target.checked })} />
            {t("menu.f.limitTime")}
          </label>
          {form.limitTime && (
            <div className="row">
              <input type="time" aria-label={t("menu.f.from")} value={form.from} onChange={(e) => set({ from: e.target.value })} />
              <span>–</span>
              <input type="time" aria-label={t("menu.f.until")} value={form.until} onChange={(e) => set({ until: e.target.value })} />
            </div>
          )}
          {err("serves")}
        </fieldset>

        <h3 className="drawer-sub">{t("menu.f.price")}</h3>
        {sizes.length === 0 ? (
          <Field id="d-price" label={t("menu.f.priceRupees")} error={err("price_paise")}>
            <input id="d-price" inputMode="decimal" value={form.price} onChange={(e) => set({ price: e.target.value })} placeholder="249" />
          </Field>
        ) : (
          <div className="sub-list">
            <p className="muted hint">{t("menu.f.sizesHint")}</p>
            {sizes.map((s, i) => (
              <div key={s.id ?? `n${i}`}>
                <div className="row">
                  <input aria-label={t("menu.f.sizeName")} placeholder={t("menu.f.sizeName")} value={s.name} maxLength={40} onChange={(e) => setSize(i, { name: e.target.value })} />
                  <input aria-label={t("menu.f.priceRupees")} className="price" inputMode="decimal" placeholder="₹" value={s.price} onChange={(e) => setSize(i, { price: e.target.value })} />
                  <button type="button" className="btn btn-small" onClick={() => set({ sizes: sizes.filter((_, j) => j !== i) })} aria-label={t("menu.remove")}>
                    ✕
                  </button>
                </div>
                {err(`variants.${i}`)}
              </div>
            ))}
            {err("variants")}
          </div>
        )}
        <button
          type="button"
          className="link"
          onClick={() => set({ sizes: sizes.length ? [...sizes, { name: "", price: "" }] : [{ name: t("menu.f.half"), price: form.price }, { name: t("menu.f.full"), price: "" }] })}
        >
          + {sizes.length ? t("menu.f.addSize") : t("menu.f.hasSizes")}
        </button>

        <h3 className="drawer-sub">{t("menu.f.addons")}</h3>
        <p className="muted hint">{t("menu.f.addonsHint")}</p>
        {groups.map((g, i) => (
          <div key={g.id ?? `g${i}`} className="sub-list">
            <div className="row">
              <input aria-label={t("menu.f.groupName")} placeholder={t("menu.f.groupName")} value={g.name} maxLength={60} onChange={(e) => setGroup(i, { name: e.target.value })} />
              <button type="button" className="btn btn-small" onClick={() => set({ groups: groups.filter((_, j) => j !== i) })}>
                {t("menu.f.removeGroup")}
              </button>
            </div>
            <div className="row">
              <label className="check">
                <input type="checkbox" checked={g.required} onChange={(e) => setGroup(i, { required: e.target.checked })} />
                {t("menu.f.required")}
              </label>
              <label className="check">
                {t("menu.f.pickUpTo")}
                <input type="number" className="price" min={1} max={Math.max(1, g.addons.length)} value={g.max} onChange={(e) => setGroup(i, { max: e.target.value })} />
              </label>
            </div>
            {err(`addon_groups.${i}`)}
            {g.addons.map((a, j) => (
              <div key={a.id ?? `a${j}`}>
                <div className="row">
                  <button
                    type="button"
                    className={a.isVeg ? "veg-btn" : "veg-btn non"}
                    onClick={() => setGroup(i, { addons: g.addons.map((x, k) => (k === j ? { ...x, isVeg: !x.isVeg } : x)) })}
                    aria-label={a.isVeg ? t("restaurant.veg") : t("restaurant.nonVeg")}
                    title={t("menu.f.tapVeg")}
                  >
                    <span className={a.isVeg ? "veg" : "veg non"} />
                  </button>
                  <input aria-label={t("menu.f.addonName")} placeholder={t("menu.f.addonName")} value={a.name} maxLength={60} onChange={(e) => setGroup(i, { addons: g.addons.map((x, k) => (k === j ? { ...x, name: e.target.value } : x)) })} />
                  <input aria-label={t("menu.f.priceRupees")} className="price" inputMode="decimal" placeholder="₹ 0" value={a.price} onChange={(e) => setGroup(i, { addons: g.addons.map((x, k) => (k === j ? { ...x, price: e.target.value } : x)) })} />
                  <label className="check" title={t("rest.menu.inStock")}>
                    <input type="checkbox" checked={a.isAvailable} onChange={(e) => setGroup(i, { addons: g.addons.map((x, k) => (k === j ? { ...x, isAvailable: e.target.checked } : x)) })} />
                    {t("rest.menu.inStock")}
                  </label>
                  <button type="button" className="btn btn-small" onClick={() => setGroup(i, { addons: g.addons.filter((_, k) => k !== j) })} aria-label={t("menu.remove")}>
                    ✕
                  </button>
                </div>
                {err(`addon_groups.${i}.addons.${j}`)}
              </div>
            ))}
            <div className="row">
              <button type="button" className="link" onClick={() => setGroup(i, { addons: [...g.addons, { name: "", price: "", isVeg: form.isVeg, isAvailable: true }] })}>
                + {t("menu.f.addAddon")}
              </button>
              {i > 0 && (
                <button type="button" className="link" onClick={() => set({ groups: move(groups, i, -1) })}>
                  ↑ {t("menu.moveUp")}
                </button>
              )}
            </div>
          </div>
        ))}
        {err("addon_groups")}
        <button
          type="button"
          className="link"
          onClick={() => set({ groups: [...groups, { name: "", required: false, max: "1", addons: [{ name: "", price: "", isVeg: form.isVeg, isAvailable: true }] }] })}
        >
          + {t("menu.f.addGroup")}
        </button>

        <h3 className="drawer-sub">{t("menu.f.photo")}</h3>
        {item ? (
          <div className="row">
            {photo ? <img src={photo} alt="" className="dish-photo" loading="lazy" /> : <span className="muted">{t("menu.f.noPhoto")}</span>}
            <label className="btn btn-small">
              {photoBusy ? t("common.wait") : photo ? t("menu.f.changePhoto") : t("menu.f.addPhoto")}
              <input
                type="file"
                accept="image/jpeg,image/png,image/webp"
                className="sr-only"
                disabled={photoBusy}
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) void uploadPhoto(f);
                  e.target.value = "";
                }}
              />
            </label>
            {photo && (
              <button type="button" className="link" onClick={() => void removePhoto()}>
                {t("menu.f.removePhoto")}
              </button>
            )}
          </div>
        ) : (
          <p className="muted hint">{t("menu.f.photoAfterSave")}</p>
        )}
        {photoErr && (
          <p className="error" role="alert">
            {photoErr}
          </p>
        )}

        {failed && (
          <p className="error" role="alert">
            {t("common.error")}
          </p>
        )}
        {Object.keys(problems).length > 0 && (
          <p className="error" role="alert">
            {t("menu.err.fix")}
          </p>
        )}
        <div className="drawer-foot">
          {item &&
            (confirmDelete ? (
              <>
                <span>{t("menu.confirmDelete")}</span>
                <button type="button" className="btn btn-danger btn-small" onClick={() => void remove()} disabled={saving}>
                  {t("menu.yesDelete")}
                </button>
                <button type="button" className="btn btn-small" onClick={() => setConfirmDelete(false)}>
                  {t("common.cancel")}
                </button>
              </>
            ) : (
              <button type="button" className="btn btn-danger btn-small" onClick={() => setConfirmDelete(true)}>
                {t("menu.deleteDish")}
              </button>
            ))}
          <span style={{ flex: 1 }} />
          <button type="submit" className="btn btn-primary" disabled={saving}>
            {saving ? t("common.wait") : item ? t("menu.saveChanges") : t("menu.addDish")}
          </button>
        </div>
      </form>
    </dialog>
  );
}

function Field({ id, label, hint, error, children }: { id: string; label: string; hint?: string; error?: ReactNode; children: ReactNode }) {
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {children}
      {hint && <span className="muted hint">{hint}</span>}
      {error}
    </div>
  );
}

function Problem({ code }: { code: string }) {
  const { t } = useI18n();
  return (
    <span className="error" role="alert">
      {t(`menu.err.${code}` as MessageKey)}
    </span>
  );
}
