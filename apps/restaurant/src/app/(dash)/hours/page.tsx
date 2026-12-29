"use client";

import type { MessageKey } from "@fd/i18n";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { PickupControl } from "@/components/PickupControl";
import { copyToAll, MAX_RANGES, pastMidnight, toSlots, toWeek, type Week, weekProblem } from "@/lib/hours";
import { useI18n } from "@/lib/i18n";
import { useRestaurant } from "@/lib/restaurant";
import { useSession } from "@/lib/session";

// Monday first, the way people read a week; day numbers stay 0 = Sunday.
const ORDER = [1, 2, 3, 4, 5, 6, 0];

/** Opening hours: customers can't order outside them. */
export default function HoursPage() {
  const { api } = useSession();
  const { t } = useI18n();
  const restaurant = useRestaurant();
  const qc = useQueryClient();
  const key = ["hours", restaurant.id];

  const hours = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data, error } = await api.catalog.GET("/v1/restaurants/{id}/hours", { params: { path: { id: restaurant.id } } });
      if (error) throw new Error(error.error.message);
      return toWeek(data.hours);
    },
  });
  // Edits on top of the saved week; null means "nothing changed yet".
  const [edits, setEdits] = useState<Week | null>(null);
  const week = edits ?? hours.data;
  const [saved, setSaved] = useState(false);

  const save = useMutation({
    mutationFn: async (w: Week) => {
      const { error } = await api.catalog.PUT("/v1/restaurants/{id}/hours", {
        params: { path: { id: restaurant.id } },
        body: { hours: toSlots(w) },
      });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: async () => {
      setEdits(null);
      setSaved(true);
      await qc.invalidateQueries({ queryKey: key });
      await qc.invalidateQueries({ queryKey: ["restaurant", restaurant.id] });
    },
  });

  if (!week) {
    return (
      <main className="page">
        <h1 style={{ marginTop: 0 }}>{t("rest.hours.title")}</h1>
        {hours.isError ? <p className="error">{t("common.error")}</p> : <p className="muted">{t("common.wait")}</p>}
      </main>
    );
  }

  const change = (fn: (w: Week) => Week) => {
    setSaved(false);
    setEdits(fn(structuredClone(week)));
  };
  const problem = weekProblem(week);

  return (
    <main className="page">
      <h1 style={{ marginTop: 0 }}>{t("rest.hours.title")}</h1>
      <p className="muted">{t("rest.hours.hint")}</p>

      <label className="check" style={{ margin: "12px 0" }}>
        <input type="checkbox" checked={week.alwaysOpen} onChange={(e) => change((w) => ({ ...w, alwaysOpen: e.target.checked }))} />
        {t("rest.hours.alwaysOpen")}
      </label>

      {!week.alwaysOpen && (
        <div className="hours">
          {ORDER.map((day) => {
            const d = week.days[day]!;
            const dayName = t(`rest.hours.day${day}` as MessageKey);
            return (
              <div key={day} className={d.open ? "hours-day" : "hours-day off"}>
                <button
                  className="switch"
                  role="switch"
                  aria-checked={d.open}
                  aria-label={dayName}
                  onClick={() => change((w) => ((w.days[day]!.open = !d.open), w))}
                  style={{ background: "none", border: 0, minWidth: 150, justifyContent: "flex-start" }}
                >
                  <span className="track" />
                  {dayName}
                </button>
                {d.open ? (
                  <div className="hours-ranges">
                    {d.ranges.map((r, i) => (
                      <div key={i} className="hours-range">
                        <input type="time" value={r.opens} aria-label={t("rest.hours.opens", { day: dayName })}
                          onChange={(e) => change((w) => ((w.days[day]!.ranges[i]!.opens = e.target.value), w))} />
                        <span aria-hidden>–</span>
                        <input type="time" value={r.closes} aria-label={t("rest.hours.closes", { day: dayName })}
                          onChange={(e) => change((w) => ((w.days[day]!.ranges[i]!.closes = e.target.value), w))} />
                        {pastMidnight(r) && <span className="muted">{t("rest.hours.nextDay")}</span>}
                        {d.ranges.length > 1 && (
                          <button className="btn btn-small" onClick={() => change((w) => (w.days[day]!.ranges.splice(i, 1), w))}>
                            {t("rest.hours.remove")}
                          </button>
                        )}
                      </div>
                    ))}
                    <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
                      {d.ranges.length < MAX_RANGES && (
                        <button className="btn btn-small"
                          onClick={() => change((w) => (w.days[day]!.ranges.push({ opens: "19:00", closes: "23:00" }), w))}>
                          {t("rest.hours.addBreak")}
                        </button>
                      )}
                      <button className="btn btn-small" onClick={() => change((w) => copyToAll(w, day))}>
                        {t("rest.hours.copyAll")}
                      </button>
                    </div>
                  </div>
                ) : (
                  <span className="muted">{t("rest.hours.closedDay")}</span>
                )}
              </div>
            );
          })}
        </div>
      )}

      {problem && <div className="banner banner-warn" role="alert">{t(problem)}</div>}
      {save.isError && <div className="banner banner-warn" role="alert">{save.error.message}</div>}
      {saved && !edits && <p className="ok" role="status">{t("rest.hours.saved")}</p>}
      <div style={{ display: "flex", gap: 12, marginTop: 16 }}>
        <button className="btn btn-primary" disabled={!edits || !!problem || save.isPending} onClick={() => save.mutate(week)}>
          {save.isPending ? t("common.wait") : t("rest.hours.save")}
        </button>
        {edits && (
          <button className="btn" onClick={() => setEdits(null)}>
            {t("rest.hours.undo")}
          </button>
        )}
      </div>
      <PickupControl id={restaurant.id} />
    </main>
  );
}
