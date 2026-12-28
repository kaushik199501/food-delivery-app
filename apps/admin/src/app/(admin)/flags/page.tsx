"use client";

import type { Flag } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { Empty, ErrorNote, when } from "@/components/ui";
import { audience, emptyFlag, type FlagForm, fromFlag, GROUPS, KEY_RULE, toKey } from "@/lib/flags";
import { useSession } from "@/lib/session";

const KEY = ["flags"];

/**
 * Feature flags (#31, admins): switch a feature on or off without a new app
 * release, for some zones, some kinds of people or a share of them. The apps
 * check them when they start and every few minutes.
 */
export default function FlagsPage() {
  const { api } = useSession();
  const qc = useQueryClient();
  const [form, setForm] = useState<FlagForm | null>(null);
  const flags = useQuery({
    queryKey: KEY,
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/admin/flags", { cache: "no-store" });
      if (!data) throw new Error("Could not load flags");
      return data.flags;
    },
  });
  const zones = useQuery({
    queryKey: ["zones"],
    queryFn: async () => (await api.catalog.GET("/v1/admin/zones")).data?.zones ?? [],
  });
  const zoneName = (id: string) => zones.data?.find((z) => z.id === id)?.name ?? "a removed zone";

  const save = useMutation({
    mutationFn: async (f: FlagForm) => {
      const { error } = await api.catalog.PUT("/v1/admin/flags/{key}", {
        params: { path: { key: f.key } },
        body: { description: f.description, enabled: f.enabled, percent: f.percent, zones: f.zones, groups: f.groups },
      });
      if (error) throw new Error(error.error.message);
    },
    // Optimistic: the switch moves at once and goes back if refused.
    onMutate: async (f) => {
      await qc.cancelQueries({ queryKey: KEY });
      const before = qc.getQueryData<Flag[]>(KEY);
      qc.setQueryData<Flag[]>(KEY, (l) => {
        const next = { ...f, updated_at: new Date().toISOString() } as Flag;
        return l?.some((x) => x.key === f.key) ? l.map((x) => (x.key === f.key ? next : x)) : [...(l ?? []), next];
      });
      return { before };
    },
    onError: (_e, _f, c) => qc.setQueryData(KEY, c?.before),
    onSuccess: () => setForm(null),
    onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
  });
  const remove = useMutation({
    mutationFn: async (key: string) => {
      const { error } = await api.catalog.DELETE("/v1/admin/flags/{key}", { params: { path: { key } } });
      if (error) throw new Error(error.error.message);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: KEY }),
  });

  return (
    <main>
      <h1>Feature flags</h1>
      <p className="muted">
        Switch a feature on or off without a new app release: everywhere, in some zones, for some kinds of people, or for a share of them first.
        Apps pick up a change within a few minutes. A flag that doesn&apos;t exist counts as off.
      </p>
      {!form && (
        <p>
          <button className="btn btn-primary" onClick={() => setForm(emptyFlag())}>
            Add a flag
          </button>
        </p>
      )}
      {form && <FlagEditor form={form} setForm={setForm} zones={zones.data ?? []} busy={save.isPending} error={save.error} onSave={() => save.mutate(form)} />}
      <ErrorNote error={flags.error ?? remove.error} />
      {flags.data?.length === 0 && <Empty>No flags yet.</Empty>}
      {flags.data && flags.data.length > 0 && (
        <table className="grid">
          <thead>
            <tr>
              <th>Flag</th>
              <th>Who gets it</th>
              <th>On</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {flags.data.map((f) => (
              <tr key={f.key}>
                <td>
                  <code>{f.key}</code>
                  {f.description && <div className="muted">{f.description}</div>}
                  <div className="muted">Changed {when(f.updated_at)}</div>
                </td>
                <td>{audience(f, zoneName)}</td>
                <td>
                  <input
                    type="checkbox"
                    aria-label={`${f.key} on`}
                    checked={f.enabled}
                    style={{ width: 22, height: 22 }}
                    onChange={() => save.mutate({ ...fromFlag(f), enabled: !f.enabled })}
                  />
                </td>
                <td className="actions">
                  <button className="btn btn-small" onClick={() => setForm(fromFlag(f))}>
                    Edit
                  </button>
                  <button
                    className="btn btn-small"
                    onClick={() => {
                      if (window.confirm(`Remove ${f.key}? Apps will treat it as off.`)) remove.mutate(f.key);
                    }}
                  >
                    Remove
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </main>
  );
}

function FlagEditor(props: {
  form: FlagForm;
  setForm: (f: FlagForm | null) => void;
  zones: { id: string; name: string }[];
  busy: boolean;
  error: unknown;
  onSave: () => void;
}) {
  const { form: f, setForm, zones } = props;
  const set = (p: Partial<FlagForm>) => setForm({ ...f, ...p });
  const toggle = <T,>(list: T[], v: T) => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);
  const keyOK = KEY_RULE.test(f.key);
  return (
    <form
      className="panel"
      onSubmit={(e) => {
        e.preventDefault();
        props.onSave();
      }}
    >
      <h2 style={{ marginTop: 0 }}>{f.isNew ? "Add a flag" : `Edit ${f.key}`}</h2>
      {f.isNew && (
        <div className="field">
          <label htmlFor="fl-key">Name the apps use</label>
          <input id="fl-key" autoFocus value={f.key} onChange={(e) => set({ key: toKey(e.target.value) })} placeholder="e.g. new_checkout" />
          {f.key && !keyOK && <span className="bad-text">Use 2 or more lower-case letters, digits or _ starting with a letter.</span>}
        </div>
      )}
      <div className="field">
        <label htmlFor="fl-desc">What it does</label>
        <input id="fl-desc" maxLength={200} value={f.description} onChange={(e) => set({ description: e.target.value })} />
      </div>
      <label style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 36 }}>
        <input type="checkbox" checked={f.enabled} onChange={() => set({ enabled: !f.enabled })} /> <strong>On</strong>
      </label>
      <fieldset className="field">
        <legend>Who (none ticked = everyone)</legend>
        {GROUPS.map((g) => (
          <label key={g.value} style={{ display: "inline-flex", gap: 6, alignItems: "center", minHeight: 36, marginRight: 16 }}>
            <input type="checkbox" checked={f.groups.includes(g.value)} onChange={() => set({ groups: toggle(f.groups, g.value) })} /> {g.label}
          </label>
        ))}
      </fieldset>
      {zones.length > 0 && (
        <fieldset className="field">
          <legend>Where (none ticked = everywhere)</legend>
          {zones.map((z) => (
            <label key={z.id} style={{ display: "inline-flex", gap: 6, alignItems: "center", minHeight: 36, marginRight: 16 }}>
              <input type="checkbox" checked={f.zones.includes(z.id)} onChange={() => set({ zones: toggle(f.zones, z.id) })} /> {z.name}
            </label>
          ))}
        </fieldset>
      )}
      <div className="field">
        <label htmlFor="fl-pct">Share of them: {f.percent}%</label>
        <input id="fl-pct" type="range" min={0} max={100} step={5} value={f.percent} onChange={(e) => set({ percent: Number(e.target.value) })} />
        <span className="muted">The same people stay in as you raise it. People not signed in only get it at 100%.</span>
      </div>
      <ErrorNote error={props.error} />
      <div className="actions">
        <button className="btn btn-primary" disabled={!keyOK || props.busy}>
          {props.busy ? "Saving…" : "Save"}
        </button>
        <button type="button" className="btn" onClick={() => setForm(null)}>
          Cancel
        </button>
      </div>
    </form>
  );
}
