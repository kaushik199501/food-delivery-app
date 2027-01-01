"use client";

import type { MenuCategory, MenuItem, RestaurantPage } from "@fd/api-client";
import type { MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";

import { DishEditor } from "@/components/DishEditor";
import { useI18n } from "@/lib/i18n";
import { move } from "@/lib/menuEditor";
import { useRestaurant } from "@/lib/restaurant";
import { fetchRestaurantPage } from "@/lib/restaurantPage";
import { useSession } from "@/lib/session";

type Editing = { item: MenuItem | null; categoryId: string } | null;

/**
 * The menu. Everyone can switch dishes in and out of stock; owners also add
 * and change sections and dishes. Every change shows at once and is undone
 * if the server refuses it.
 */
export default function MenuPage() {
  const { api } = useSession();
  const { t, money } = useI18n();
  const restaurant = useRestaurant();
  const qc = useQueryClient();
  const key = ["restaurant", restaurant.id];
  const [q, setQ] = useState("");
  const [onlyOff, setOnlyOff] = useState(false);
  const [editing, setEditing] = useState<Editing>(null);
  const [newSection, setNewSection] = useState<string | null>(null);
  const [renaming, setRenaming] = useState<{ id: string; name: string } | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const owner = restaurant.isManager; // the kitchen can only mark dishes sold out

  // Same cache entry as the top bar, so the menu shows up instantly.
  const page = useQuery({ queryKey: key, queryFn: () => fetchRestaurantPage(api, restaurant.id) });
  const refresh = () => qc.invalidateQueries({ queryKey: key });

  /** Change the cached page now; put it back if the call fails. */
  function optimistic<V>(apply: (p: RestaurantPage, v: V) => RestaurantPage, call: (v: V) => Promise<{ error?: { error: { code: string } } }>) {
    return {
      mutationFn: async (v: V) => {
        const { error } = await call(v);
        if (error) throw new Error(error.error.code);
      },
      onMutate: async (v: V) => {
        setProblem(null);
        await qc.cancelQueries({ queryKey: key });
        const before = qc.getQueryData<RestaurantPage>(key);
        qc.setQueryData<RestaurantPage>(key, (old) => (old ? apply(old, v) : old));
        return { before };
      },
      onError: (e: Error, _v: V, ctx?: { before?: RestaurantPage }) => {
        qc.setQueryData(key, ctx?.before);
        setProblem(e.message === "conflict" ? "menu.err.sectionNotEmpty" : "common.error");
      },
      onSettled: refresh,
    };
  }

  const mapItems = (p: RestaurantPage, f: (i: MenuItem) => MenuItem): RestaurantPage => ({ ...p, menu: p.menu.map((c) => ({ ...c, items: c.items.map(f) })) });
  const path = { id: restaurant.id };

  const toggle = useMutation(
    optimistic<{ itemID: string; available: boolean }>(
      (p, v) => mapItems(p, (i) => (i.id === v.itemID ? { ...i, is_available: v.available } : i)),
      (v) => api.catalog.PUT("/v1/restaurants/{id}/items/{itemID}/availability", { params: { path: { ...path, itemID: v.itemID } }, body: { available: v.available } }),
    ),
  );
  const orderSections = useMutation(
    optimistic<string[]>(
      (p, ids) => ({ ...p, menu: ids.map((id) => p.menu.find((c) => c.id === id)!).filter(Boolean) }),
      (ids) => api.catalog.PUT("/v1/restaurants/{id}/categories/order", { params: { path }, body: { ids } }),
    ),
  );
  const orderDishes = useMutation(
    optimistic<{ categoryID: string; ids: string[] }>(
      (p, v) => ({ ...p, menu: p.menu.map((c) => (c.id === v.categoryID ? { ...c, items: v.ids.map((id) => c.items.find((i) => i.id === id)!) } : c)) }),
      (v) => api.catalog.PUT("/v1/restaurants/{id}/categories/{categoryID}/order", { params: { path: { ...path, categoryID: v.categoryID } }, body: { ids: v.ids } }),
    ),
  );
  const deleteSection = useMutation(
    optimistic<string>(
      (p, id) => ({ ...p, menu: p.menu.filter((c) => c.id !== id) }),
      (id) => api.catalog.DELETE("/v1/restaurants/{id}/categories/{categoryID}", { params: { path: { ...path, categoryID: id } } }),
    ),
  );
  const renameSection = useMutation(
    optimistic<{ id: string; name: string; serves: MenuCategory["serves"] }>(
      (p, v) => ({ ...p, menu: p.menu.map((c) => (c.id === v.id ? { ...c, name: v.name } : c)) }),
      (v) => api.catalog.PUT("/v1/restaurants/{id}/categories/{categoryID}", { params: { path: { ...path, categoryID: v.id } }, body: { name: v.name, serves: v.serves } }),
    ),
  );
  const addSection = useMutation({
    mutationFn: async (name: string) => {
      const { error } = await api.catalog.POST("/v1/restaurants/{id}/categories", { params: { path }, body: { name } });
      if (error) throw new Error(error.error.fields?.name ?? "error");
    },
    onSuccess: () => {
      setNewSection(null);
      void refresh();
    },
    onError: (e: Error) => setProblem(e.message === "duplicate" ? "menu.err.sectionDuplicate" : e.message === "length" ? "menu.err.sectionName" : "common.error"),
  });

  const all = useMemo(() => page.data?.menu ?? [], [page.data]);
  const menu = useMemo(() => {
    const needle = q.trim().toLowerCase();
    const filtering = !!needle || onlyOff;
    return all
      .map((c) => ({ ...c, items: c.items.filter((i) => (!needle || i.name.toLowerCase().includes(needle)) && (!onlyOff || !i.is_available)) }))
      .filter((c) => (owner && !filtering) || c.items.length > 0);
  }, [all, q, onlyOff, owner]);
  const offCount = all.reduce((n, c) => n + c.items.filter((i) => !i.is_available).length, 0);
  const filtering = !!q.trim() || onlyOff;
  const sectionIds = all.map((c) => c.id);

  return (
    <main className="page">
      <h1 style={{ marginTop: 0 }}>{t("rest.menu.title")}</h1>
      <p className="muted">{owner ? t("menu.ownerHint") : t("rest.menu.hint")}</p>
      <div style={{ display: "flex", gap: 12, flexWrap: "wrap", alignItems: "center", margin: "12px 0" }}>
        <input type="search" className="search" placeholder={t("rest.menu.search")} aria-label={t("rest.menu.search")} value={q} onChange={(e) => setQ(e.target.value)} />
        <label className="check">
          <input type="checkbox" checked={onlyOff} onChange={(e) => setOnlyOff(e.target.checked)} />
          {t("rest.menu.onlyOff", { count: offCount })}
        </label>
        {owner && (
          <>
            <button className="btn" onClick={() => setNewSection("")}>
              + {t("menu.addSection")}
            </button>
            <button className="btn btn-primary" disabled={all.length === 0} onClick={() => setEditing({ item: null, categoryId: all[0]?.id ?? "" })}>
              + {t("menu.addDish")}
            </button>
          </>
        )}
      </div>

      {problem && (
        <div className="banner banner-warn" role="alert">
          {t(problem as MessageKey)}
        </div>
      )}
      {newSection !== null && (
        <form
          className="panel row"
          style={{ marginBottom: 12 }}
          onSubmit={(e) => {
            e.preventDefault();
            addSection.mutate(newSection.trim());
          }}
        >
          <label htmlFor="new-section">{t("menu.sectionName")}</label>
          <input id="new-section" autoFocus maxLength={60} value={newSection} placeholder={t("menu.sectionExample")} onChange={(e) => setNewSection(e.target.value)} />
          <button className="btn btn-primary btn-small" disabled={addSection.isPending}>
            {t("menu.addSection")}
          </button>
          <button type="button" className="btn btn-small" onClick={() => setNewSection(null)}>
            {t("common.cancel")}
          </button>
        </form>
      )}

      {page.isLoading && <p className="muted">{t("common.wait")}</p>}
      {page.isError && <p className="error">{t("common.error")}</p>}
      {!page.isLoading && all.length === 0 && owner && (
        <div className="empty">
          <p>{t("menu.emptyOwner")}</p>
          <button className="btn btn-primary" onClick={() => setNewSection("")}>
            + {t("menu.addFirstSection")}
          </button>
        </div>
      )}
      {!page.isLoading && all.length > 0 && menu.length === 0 && <p className="muted">{t("rest.menu.none")}</p>}

      {menu.map((c) => {
        const si = sectionIds.indexOf(c.id);
        const full = all[si]!;
        const itemIds = full.items.map((i) => i.id);
        return (
          <section key={c.id}>
            <div className="menu-cat-row">
              {renaming?.id === c.id ? (
                <form
                  className="row"
                  onSubmit={(e) => {
                    e.preventDefault();
                    renameSection.mutate({ id: c.id, name: renaming.name.trim(), serves: c.serves });
                    setRenaming(null);
                  }}
                >
                  <input autoFocus aria-label={t("menu.sectionName")} maxLength={60} value={renaming.name} onChange={(e) => setRenaming({ id: c.id, name: e.target.value })} />
                  <button className="btn btn-small btn-primary">{t("common.save")}</button>
                  <button type="button" className="btn btn-small" onClick={() => setRenaming(null)}>
                    {t("common.cancel")}
                  </button>
                </form>
              ) : (
                <h2 className="menu-cat">
                  {c.name} <span className="muted">({full.items.length})</span>
                </h2>
              )}
              {owner && !filtering && renaming?.id !== c.id && (
                <div className="row">
                  <button className="btn btn-small" onClick={() => setEditing({ item: null, categoryId: c.id })}>
                    + {t("menu.addDishHere")}
                  </button>
                  <button className="btn btn-small" onClick={() => setRenaming({ id: c.id, name: c.name })}>
                    {t("menu.rename")}
                  </button>
                  <button className="btn btn-small" disabled={si === 0} aria-label={t("menu.moveUpNamed", { name: c.name })} onClick={() => orderSections.mutate(move(sectionIds, si, -1))}>
                    ↑
                  </button>
                  <button className="btn btn-small" disabled={si === sectionIds.length - 1} aria-label={t("menu.moveDownNamed", { name: c.name })} onClick={() => orderSections.mutate(move(sectionIds, si, 1))}>
                    ↓
                  </button>
                  {full.items.length === 0 && (
                    <button className="btn btn-small btn-danger" onClick={() => deleteSection.mutate(c.id)}>
                      {t("menu.deleteSection")}
                    </button>
                  )}
                </div>
              )}
            </div>
            {owner && c.items.length === 0 && <p className="muted">{t("menu.sectionEmpty")}</p>}
            <ul style={{ listStyle: "none", padding: 0, margin: 0 }}>
              {c.items.map((i) => {
                const ii = itemIds.indexOf(i.id);
                return (
                  <li key={i.id} className={i.is_available ? "menu-row" : "menu-row off"}>
                    {i.image_url ? <img src={i.image_url} alt="" className="dish-thumb" loading="lazy" /> : null}
                    <span className={i.is_veg ? "veg" : "veg non"} aria-label={i.is_veg ? t("restaurant.veg") : t("restaurant.nonVeg")} />
                    <span className="title">
                      {i.name}
                      {(i.variants.length > 0 || i.addon_groups.length > 0) && (
                        <span className="muted hint">
                          {" "}
                          · {[i.variants.length ? t("menu.nSizes", { count: i.variants.length }) : "", i.addon_groups.length ? t("menu.hasAddons") : ""].filter(Boolean).join(" · ")}
                        </span>
                      )}
                    </span>
                    <span className="muted">
                      {i.variants.length ? `${t("dish.from")} ` : ""}
                      {money(i.price_paise)}
                    </span>
                    <button
                      className="switch"
                      role="switch"
                      aria-checked={i.is_available}
                      aria-label={i.name}
                      onClick={() => toggle.mutate({ itemID: i.id, available: !i.is_available })}
                      style={{ background: "none", border: 0 }}
                    >
                      <span className="track" />
                      {i.is_available ? t("rest.menu.inStock") : t("rest.menu.outOfStock")}
                    </button>
                    {owner && (
                      <span className="row">
                        {!filtering && (
                          <>
                            <button className="btn btn-small" disabled={ii === 0} aria-label={t("menu.moveUpNamed", { name: i.name })} onClick={() => orderDishes.mutate({ categoryID: c.id, ids: move(itemIds, ii, -1) })}>
                              ↑
                            </button>
                            <button className="btn btn-small" disabled={ii === itemIds.length - 1} aria-label={t("menu.moveDownNamed", { name: i.name })} onClick={() => orderDishes.mutate({ categoryID: c.id, ids: move(itemIds, ii, 1) })}>
                              ↓
                            </button>
                          </>
                        )}
                        <button className="btn btn-small" onClick={() => setEditing({ item: i, categoryId: c.id })}>
                          {t("menu.edit")}
                        </button>
                      </span>
                    )}
                  </li>
                );
              })}
            </ul>
          </section>
        );
      })}

      {editing && (
        <DishEditor
          key={editing.item?.id ?? "new"}
          restaurantId={restaurant.id}
          categories={all}
          item={editing.item}
          categoryId={editing.categoryId}
          onClose={() => setEditing(null)}
          onSaved={() => void refresh()}
        />
      )}
    </main>
  );
}
