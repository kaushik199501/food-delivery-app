"use client";

import type { Favourite, FavouriteList } from "@fd/api-client";
import { inList, saveList } from "@fd/customer-core/favourites";
import Link from "next/link";
import { useState, type FormEvent } from "react";

import { useFavourites, useRefreshFavourites, useSetListed } from "@/lib/favourites";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import { restaurantPath } from "@/lib/urls";

import { Account } from "./Account";
import { Heart } from "./Heart";
import { RestaurantCard } from "./RestaurantCard";
import { Button, Dialog, Field, Retry, Spinner, VegMark } from "./ui";

/** Saved restaurants and dishes, sorted into the customer's own collections. */
export function Favourites() {
  const { t } = useI18n();
  return (
    <Account title={t("fav.title")}>
      <Saved />
    </Account>
  );
}

function Saved() {
  const { t, money } = useI18n();
  const q = useFavourites();
  const [listId, setListId] = useState<string>();
  const [naming, setNaming] = useState<FavouriteList | "new" | null>(null);
  const [deleting, setDeleting] = useState<FavouriteList | null>(null);
  const [filing, setFiling] = useState<Favourite | null>(null);

  if (q.isError && !q.data) return <Retry onRetry={() => void q.refetch()} />;
  if (!q.data) return <Spinner />;
  const saved = q.data;
  const list = saved.lists.find((l) => l.id === listId);
  const shown = inList(saved, list);
  const restaurants = shown.filter((f) => !f.dish);
  const dishes = shown.filter((f) => f.dish);
  const file = (f: Favourite, name: string) => (
    <Button kind="link" onClick={() => setFiling(f)} aria-label={`${t("fav.addTo")}: ${name}`}>
      {t("fav.addTo")}
    </Button>
  );

  return (
    <div className="stack-lg">
      {saved.favourites.length || saved.lists.length ? (
        <div className="chips">
          <button type="button" className="chip" aria-pressed={!list} onClick={() => setListId(undefined)}>
            {t("fav.all")} ({saved.favourites.length})
          </button>
          {saved.lists.map((l) => (
            <button key={l.id} type="button" className="chip" aria-pressed={list === l} onClick={() => setListId(l.id)}>
              {l.name} ({l.favourite_ids.length})
            </button>
          ))}
          <Button kind="link" onClick={() => setNaming("new")}>
            {t("fav.newList")}
          </Button>
        </div>
      ) : null}
      {list ? (
        <div className="row">
          <h2 className="grow">{list.name}</h2>
          <Button kind="link" onClick={() => setNaming(list)}>
            {t("fav.rename")}
          </Button>
          <Button kind="link" onClick={() => setDeleting(list)}>
            {t("fav.deleteList")}
          </Button>
        </div>
      ) : null}

      {!shown.length ? (
        list ? (
          <p className="muted">{t("fav.listEmpty")}</p>
        ) : (
          <div className="stack">
            <h2>{t("fav.empty")}</h2>
            <p className="muted">{t("fav.emptyHint")}</p>
            <p>
              <Link className="btn" href="/">
                {t("fav.browse")}
              </Link>
            </p>
          </div>
        )
      ) : null}
      {restaurants.length ? (
        <section className="stack">
          <h2>{t("fav.restaurants")}</h2>
          <div className="grid">
            {restaurants.map((f) => (
              <div key={f.id}>
                <RestaurantCard r={f.restaurant} />
                {f.delivers_here ? null : <p className="bad">{t("fav.notHere")}</p>}
                {file(f, f.restaurant.name)}
              </div>
            ))}
          </div>
        </section>
      ) : null}
      {dishes.length ? (
        <section className="stack">
          <h2>{t("fav.dishes")}</h2>
          <ul className="rows">
            {dishes.map((f) => {
              const d = f.dish!;
              return (
                <li key={f.id} className="between">
                  <div>
                    <h3>
                      <VegMark veg={d.is_veg} /> <Link href={restaurantPath(f.restaurant, d.id)}>{d.name}</Link>
                    </h3>
                    <p className="muted">
                      {f.restaurant.name}, {money(d.price_paise)}
                    </p>
                    {!f.delivers_here ? <p className="bad">{t("fav.notHere")}</p> : d.is_available ? null : <p className="bad">{t("restaurant.unavailable")}</p>}
                    {file(f, d.name)}
                  </div>
                  <Heart kind="dish" id={d.id} name={d.name} />
                </li>
              );
            })}
          </ul>
        </section>
      ) : null}

      {naming ? <NameList list={naming === "new" ? undefined : naming} onClose={() => setNaming(null)} /> : null}
      {deleting ? <DeleteList list={deleting} onClose={() => setDeleting(null)} /> : null}
      {filing ? <FileIn favourite={filing} lists={saved.lists} onClose={() => setFiling(null)} /> : null}
    </div>
  );
}

/** The name box, used to create a collection and to rename one. */
function NameForm({ list, onDone }: { list?: FavouriteList; onDone: () => void }) {
  const { t } = useI18n();
  const { api } = useSession();
  const refresh = useRefreshFavourites();
  const [name, setName] = useState(list?.name ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      if ((await saveList(api, name.trim(), list?.id)) === "taken") setError(t("fav.nameTaken"));
      else {
        await refresh();
        setName("");
        onDone();
      }
    } catch {
      setError(t("common.error"));
    }
    setBusy(false);
  }
  return (
    <form className="stack" onSubmit={(e) => void submit(e)}>
      <Field
        label={list ? t("fav.listName") : t("fav.newList")}
        hint={t("fav.listHint")}
        value={name}
        maxLength={40}
        required
        error={error}
        onChange={(e) => setName(e.target.value)}
      />
      <Button type="submit" kind={list ? "main" : "plain"} busy={busy} disabled={!name.trim()}>
        {t("common.save")}
      </Button>
    </form>
  );
}

function NameList({ list, onClose }: { list?: FavouriteList; onClose: () => void }) {
  const { t } = useI18n();
  return (
    <Dialog title={t(list ? "fav.rename" : "fav.newList")} onClose={onClose}>
      <NameForm list={list} onDone={onClose} />
    </Dialog>
  );
}

function DeleteList({ list, onClose }: { list: FavouriteList; onClose: () => void }) {
  const { t } = useI18n();
  const { api } = useSession();
  const refresh = useRefreshFavourites();
  const [state, setState] = useState<"ask" | "busy" | "failed">("ask");
  async function remove() {
    setState("busy");
    const res = await api.catalog.DELETE("/v1/favourites/lists/{id}", { params: { path: { id: list.id } } }).catch(() => null);
    if (!res || res.error) {
      setState("failed");
      return;
    }
    await refresh();
    onClose();
  }
  return (
    <Dialog
      title={t("fav.deleteList")}
      onClose={onClose}
      foot={
        <Button kind="danger" wide busy={state === "busy"} onClick={() => void remove()}>
          {t("fav.deleteList")}
        </Button>
      }
    >
      <p>{t("fav.deleteAsk", { name: list.name })}</p>
      {state === "failed" ? (
        <p className="bad" role="alert">
          {t("common.error")}
        </p>
      ) : null}
    </Dialog>
  );
}

/** Which collections one favourite is in. */
function FileIn({ favourite, lists, onClose }: { favourite: Favourite; lists: FavouriteList[]; onClose: () => void }) {
  const { t } = useI18n();
  const { mutate } = useSetListed();
  return (
    <Dialog
      title={favourite.dish?.name ?? favourite.restaurant.name}
      onClose={onClose}
      foot={
        <Button wide onClick={onClose}>
          {t("fav.done")}
        </Button>
      }
    >
      <div className="stack">
        {lists.map((l) => {
          const on = l.favourite_ids.includes(favourite.id);
          return (
            <label key={l.id} className="row" style={{ minHeight: 44 }}>
              <input type="checkbox" checked={on} onChange={() => mutate({ list: l.id, favourite: favourite.id, on: !on })} />
              {l.name}
            </label>
          );
        })}
        <NameForm onDone={() => undefined} />
      </div>
    </Dialog>
  );
}
