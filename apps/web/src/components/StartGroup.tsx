"use client";

import { cartRules } from "@fd/customer-core/cart";
import { errorKey } from "@fd/customer-core/errors";
import { groupCart } from "@fd/customer-core/group";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";

import { useCart } from "@/lib/cart";
import { useMyName } from "@/lib/group";
import { useI18n } from "@/lib/i18n";
import { type ApiFailure, fail } from "@/lib/place";
import { useSession } from "@/lib/session";
import { loginPath } from "@/lib/urls";

import { Button } from "./ui";

/** Turns your cart at a restaurant into one that others can join. */
export function StartGroup({ restaurantId }: { restaurantId: string }) {
  const { t } = useI18n();
  const { api, ready, signedIn } = useSession();
  const router = useRouter();
  const qc = useQueryClient();
  const mine = useMyName();
  const start = useMutation({
    mutationFn: async () => {
      const name = mine.data ?? (await mine.refetch()).data;
      const cart = useCart.getState();
      const lines = cart.restaurant?.id === restaurantId ? cartRules.toLines(cart) : [];
      const { data, error } = await api.orders.POST("/v1/groups", { body: { restaurant_id: restaurantId, name: name || t("group.host"), lines } });
      if (error) fail(error);
      return data;
    },
    onSuccess: (g) => {
      qc.setQueryData(["group", g.code], g);
      useCart.getState().replace(groupCart(g));
      router.push(`/g/${g.code}`);
    },
  });
  return (
    <div>
      <Button kind="plain" busy={start.isPending} disabled={!ready} onClick={() => (signedIn ? start.mutate() : router.push(loginPath(`/restaurant/${restaurantId}`)))}>
        {t("group.start")}
      </Button>
      <p className="muted small" style={{ marginTop: 6 }}>
        {t("group.startHint")}
      </p>
      {start.isError ? (
        <p className="bad" role="alert">
          {t(errorKey((start.error as ApiFailure).body))}
        </p>
      ) : null}
    </div>
  );
}
