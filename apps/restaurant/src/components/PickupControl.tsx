"use client";

import type { RestaurantPage } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";

/** Lets customers order ahead and collect at the counter. Shows at once, rolls back if saving fails. */
export function PickupControl({ id }: { id: string }) {
  const { api } = useSession();
  const { t } = useI18n();
  const qc = useQueryClient();
  const key = ["restaurant", id];
  const page = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants/{id}", { params: { path: { id } }, cache: "no-store" });
      if (error) throw new Error(error.error.message);
      return data;
    },
  }).data;

  const set = useMutation({
    mutationFn: async (offers_pickup: boolean) => {
      const { error } = await api.catalog.PUT("/v1/restaurants/{id}/pickup", { params: { path: { id } }, body: { offers_pickup } });
      if (error) throw new Error(error.error.message);
    },
    onMutate: async (offers_pickup) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<RestaurantPage>(key);
      qc.setQueryData<RestaurantPage>(key, (old) => (old ? { ...old, restaurant: { ...old.restaurant, offers_pickup } } : old));
      return { before };
    },
    onError: (_e, _v, c) => qc.setQueryData(key, c?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });

  return (
    <section style={{ marginTop: 32 }}>
      <h2>{t("rest.pickup.title")}</h2>
      <label className="check">
        <input type="checkbox" checked={page?.restaurant.offers_pickup ?? false} disabled={!page || set.isPending} onChange={(e) => set.mutate(e.target.checked)} />
        {t("rest.pickup.on")}
      </label>
      {set.isError && (
        <p className="error" role="alert">
          {t("common.error")}
        </p>
      )}
    </section>
  );
}
