"use client";

import type { RestaurantPage } from "@fd/api-client";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { useI18n } from "@/lib/i18n";
import { useSession } from "@/lib/session";

export const BUSY_STEPS = [10, 20, 30];
const BUSY_FOR = 60; // minutes; the kitchen can switch again any time

/**
 * Busy mode: instead of pausing, tell customers food takes longer for the
 * next hour. Changes show at once and roll back if saving fails.
 */
export function BusyControl({ id, page }: { id: string; page?: RestaurantPage }) {
  const { api } = useSession();
  const { t } = useI18n();
  const qc = useQueryClient();
  const key = ["restaurant", id];
  const current = page?.restaurant.busy_minutes ?? 0;

  const set = useMutation({
    mutationFn: async (extra: number) => {
      const { data, error } = await api.catalog.PUT("/v1/restaurants/{id}/busy", {
        params: { path: { id } },
        body: { extra_minutes: extra, for_minutes: extra ? BUSY_FOR : 0 },
      });
      if (error) throw new Error(error.error.message);
      return data;
    },
    onMutate: async (extra) => {
      await qc.cancelQueries({ queryKey: key });
      const before = qc.getQueryData<RestaurantPage>(key);
      const until = extra ? new Date(Date.now() + BUSY_FOR * 60_000).toISOString() : null;
      qc.setQueryData<RestaurantPage>(key, (old) => (old ? { ...old, restaurant: { ...old.restaurant, busy_minutes: extra, busy_until: until } } : old));
      return { before };
    },
    onError: (_e, _v, c) => qc.setQueryData(key, c?.before),
    onSettled: () => qc.invalidateQueries({ queryKey: key }),
  });

  return (
    <select
      aria-label={t("rest.busy.label")}
      className={current ? "busy-on" : undefined}
      value={current}
      disabled={!page || set.isPending}
      onChange={(e) => set.mutate(Number(e.target.value))}
      style={{ minHeight: 36, borderRadius: 8 }}
    >
      <option value={0}>{t("rest.busy.normal")}</option>
      {BUSY_STEPS.map((m) => (
        <option key={m} value={m}>
          {t("rest.busy.option", { minutes: m })}
        </option>
      ))}
      {current && !BUSY_STEPS.includes(current) ? (
        <option value={current}>{t("rest.busy.option", { minutes: current })}</option>
      ) : null}
    </select>
  );
}
