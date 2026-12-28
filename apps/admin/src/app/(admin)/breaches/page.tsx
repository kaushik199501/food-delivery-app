"use client";

import type { Breach, BreachInput } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { Empty, ErrorNote, when } from "@/components/ui";
import { fromLocal, KIND_LABELS, owed, REPORT_HOURS, toLocal } from "@/lib/breaches";
import { useSession } from "@/lib/session";

const KEY = ["breaches"];

type Form = { id?: string } & Omit<BreachInput, "detected_at" | "board_notified_at" | "people_notified_at"> & {
    detected: string;
    board: string;
    people: string;
  };

const blank = (): Form => ({ title: "", description: "", data_kinds: [], people_affected: 0, actions: "", status: "open", detected: toLocal(new Date().toISOString()), board: "", people: "" });
const fromBreach = (b: Breach): Form => ({
  id: b.id,
  title: b.title,
  description: b.description,
  data_kinds: b.data_kinds,
  people_affected: b.people_affected,
  actions: b.actions,
  status: b.status,
  detected: toLocal(b.detected_at),
  board: toLocal(b.board_notified_at),
  people: toLocal(b.people_notified_at),
});

/**
 * Personal-data breaches (#31, admins). Log one as soon as it is found; the
 * page counts down the 72 hours for the report to the Data Protection Board
 * and reminds you to tell the people affected.
 */
export default function BreachesPage() {
  const { api } = useSession();
  const qc = useQueryClient();
  const [form, setForm] = useState<Form | null>(null);
  const list = useQuery({
    queryKey: KEY,
    queryFn: async () => {
      const { data } = await api.identity.GET("/v1/admin/breaches", { cache: "no-store" });
      if (!data) throw new Error("Could not load the breach log");
      return data;
    },
    refetchInterval: 60_000,
  });
  const save = useMutation({
    mutationFn: async (f: Form) => {
      const body: BreachInput = {
        title: f.title.trim(),
        description: f.description,
        data_kinds: f.data_kinds,
        people_affected: f.people_affected,
        actions: f.actions,
        status: f.status,
        detected_at: fromLocal(f.detected)!,
        board_notified_at: fromLocal(f.board),
        people_notified_at: fromLocal(f.people),
      };
      const res = f.id
        ? await api.identity.PUT("/v1/admin/breaches/{id}", { params: { path: { id: f.id } }, body })
        : await api.identity.POST("/v1/admin/breaches", { body });
      if (res.error) throw new Error(res.error.error.message);
    },
    onSuccess: () => setForm(null),
    onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
  });
  const kinds = list.data?.data_kinds ?? Object.keys(KIND_LABELS);

  return (
    <main>
      <h1>Breach log</h1>
      <p className="muted">
        If personal data may have leaked, been lost or been seen by the wrong people, log it here straight away. The law (DPDP Act) asks us to
        tell the Data Protection Board and the people affected without delay, with a full report to the Board within {REPORT_HOURS} hours.
      </p>
      {!form && (
        <p>
          <button className="btn btn-danger" onClick={() => setForm(blank())}>
            Log a breach
          </button>
        </p>
      )}
      {form && (
        <form
          className="panel"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate(form);
          }}
        >
          <h2 style={{ marginTop: 0 }}>{form.id ? "Update breach" : "Log a breach"}</h2>
          <div className="field">
            <label htmlFor="b-title">What happened, in a line</label>
            <input id="b-title" autoFocus maxLength={200} value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} placeholder="e.g. Support laptop stolen" />
          </div>
          <div className="field">
            <label htmlFor="b-detected">When we found out</label>
            <input id="b-detected" type="datetime-local" value={form.detected} onChange={(e) => setForm({ ...form, detected: e.target.value })} />
          </div>
          <fieldset className="field">
            <legend>Kinds of data involved</legend>
            {kinds.map((k) => (
              <label key={k} style={{ display: "inline-flex", gap: 6, alignItems: "center", minHeight: 36, marginRight: 16 }}>
                <input
                  type="checkbox"
                  checked={form.data_kinds?.includes(k)}
                  onChange={() =>
                    setForm({ ...form, data_kinds: form.data_kinds?.includes(k) ? form.data_kinds.filter((x) => x !== k) : [...(form.data_kinds ?? []), k] })
                  }
                />
                {KIND_LABELS[k] ?? k}
              </label>
            ))}
          </fieldset>
          <div className="field">
            <label htmlFor="b-people">About how many people</label>
            <input id="b-people" type="number" min={0} value={form.people_affected} onChange={(e) => setForm({ ...form, people_affected: Math.max(0, Number(e.target.value)) })} />
          </div>
          <div className="field">
            <label htmlFor="b-desc">Details</label>
            <textarea id="b-desc" rows={4} maxLength={5000} value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          </div>
          <div className="field">
            <label htmlFor="b-actions">What we did about it</label>
            <textarea id="b-actions" rows={3} maxLength={5000} value={form.actions} onChange={(e) => setForm({ ...form, actions: e.target.value })} />
          </div>
          <div className="cols">
            <div className="field">
              <label htmlFor="b-board">Board told on</label>
              <input id="b-board" type="datetime-local" value={form.board} onChange={(e) => setForm({ ...form, board: e.target.value })} />
            </div>
            <div className="field">
              <label htmlFor="b-ppl">People affected told on</label>
              <input id="b-ppl" type="datetime-local" value={form.people} onChange={(e) => setForm({ ...form, people: e.target.value })} />
            </div>
          </div>
          <label style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 36 }}>
            <input type="checkbox" checked={form.status === "closed"} onChange={() => setForm({ ...form, status: form.status === "closed" ? "open" : "closed" })} />
            Closed: everything that had to be done is done
          </label>
          <ErrorNote error={save.error} />
          <div className="actions">
            <button className="btn btn-primary" disabled={form.title.trim().length < 3 || !form.detected || save.isPending}>
              {save.isPending ? "Saving…" : "Save"}
            </button>
            <button type="button" className="btn" onClick={() => setForm(null)}>
              Cancel
            </button>
          </div>
        </form>
      )}
      <ErrorNote error={list.error} />
      {list.data?.breaches.length === 0 && <Empty>No breaches logged.</Empty>}
      {list.data && list.data.breaches.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>Found</th>
              <th>What happened</th>
              <th>Still to do</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {list.data.breaches.map((b) => {
              const todo = owed(b);
              return (
                <tr key={b.id}>
                  <td>{when(b.detected_at)}</td>
                  <td>
                    <strong>{b.title}</strong>
                    <div className="muted">
                      {b.data_kinds.map((k) => KIND_LABELS[k] ?? k).join(", ") || "Kinds of data not set"} · about {b.people_affected} people
                    </div>
                  </td>
                  <td>
                    {todo.length === 0 ? (
                      <span className="pill pill-ok">{b.status === "closed" ? "Closed" : "Reported"}</span>
                    ) : (
                      todo.map((t) => (
                        <div key={t} className={t.includes("late") ? "bad-text" : undefined}>
                          {t}
                        </div>
                      ))
                    )}
                  </td>
                  <td>
                    <button className="btn btn-small" onClick={() => setForm(fromBreach(b))}>
                      Update
                    </button>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </main>
  );
}
