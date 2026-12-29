"use client";

import type { Fulfilment } from "@fd/api-client";
import { slotDays } from "@fd/customer-core/orderKinds";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { useI18n } from "@/lib/i18n";
import { fail } from "@/lib/place";
import { useSession } from "@/lib/session";

import { Dialog, RadioChip, Retry, Spinner } from "./ui";

/** Days on top, half-hour times under them. Picking a time closes it. */
export function SlotPicker({
  restaurantId,
  at,
  fulfilment,
  value,
  onPick,
  onClose,
}: {
  restaurantId: string;
  at: { lat: number; lng: number };
  fulfilment: Fulfilment;
  value?: string;
  onPick: (start: string) => void;
  onClose: () => void;
}) {
  const { t, locale } = useI18n();
  const { api } = useSession();
  const pickup = fulfilment === "pickup";
  const slots = useQuery({
    queryKey: ["slots", restaurantId, pickup ? "pickup" : at],
    staleTime: 60_000,
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants/{id}/slots", {
        params: { path: { id: restaurantId }, query: pickup ? { pickup: true } : { lat: at.lat, lng: at.lng } },
      });
      if (error) fail(error);
      return data.slots;
    },
  });
  const days = slotDays(t, locale, slots.data ?? []);
  const [picked, setPicked] = useState<string | null>(null);
  const chosen = value && new Date(value).getTime();
  const day = days.find((d) => d.key === picked) ?? days.find((d) => d.slots.some((s) => new Date(s.start).getTime() === chosen)) ?? days[0];

  return (
    <Dialog title={t("when.later")} onClose={onClose}>
      {slots.isPending ? (
        <Spinner />
      ) : slots.isError ? (
        <Retry onRetry={() => void slots.refetch()} />
      ) : !day ? (
        <p>{t("when.none")}</p>
      ) : (
        <>
          <fieldset>
            <legend className="sr">{t("when.day")}</legend>
            <div className="chips">
              {days.map((d) => (
                <RadioChip key={d.key} name="day" checked={d.key === day.key} onChange={() => setPicked(d.key)}>
                  {d.name}
                </RadioChip>
              ))}
            </div>
          </fieldset>
          <ul className="times" aria-label={day.name}>
            {day.slots.map((s) => (
              <li key={s.start}>
                <button
                  type="button"
                  aria-pressed={new Date(s.start).getTime() === chosen}
                  onClick={() => {
                    onPick(s.start);
                    onClose();
                  }}
                >
                  {s.label}
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
    </Dialog>
  );
}
