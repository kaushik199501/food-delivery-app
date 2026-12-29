"use client";

import { isSaved, type SavedKind } from "@fd/customer-core/favourites";
import { useRouter } from "next/navigation";

import { useFavourites, useSetSaved } from "@/lib/favourites";
import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";
import { loginPath } from "@/lib/urls";

import { Icon } from "./icons";

/** Saves a restaurant or dish. Not logged in: goes to login and comes back. */
export function Heart({ kind, id, name, size }: { kind: SavedKind; id: string; name: string; size?: number }) {
  const { t } = useI18n();
  const { ready, signedIn } = useSession();
  const router = useRouter();
  const on = isSaved(useFavourites().data, kind, id);
  const { mutate } = useSetSaved();
  return (
    <button
      type="button"
      className="heart"
      disabled={!ready}
      aria-pressed={on}
      aria-label={t("fav.save", { name })}
      onClick={() => (signedIn ? mutate({ kind, id, on: !on }) : router.push(loginPath(window.location.pathname + window.location.search)))}
    >
      <Icon name="heart" size={size} solid={on} />
    </button>
  );
}
