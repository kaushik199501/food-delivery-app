"use client";

import type { AdminBanner } from "@fd/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { Empty, ErrorNote, when } from "@/components/ui";
import { type BannerForm, bannerStatus, COLLECTIONS, emptyBanner, fromBanner, PROBLEMS, TARGET_KINDS, toInput } from "@/lib/banners";
import { useSession } from "@/lib/session";

const STATUS: Record<ReturnType<typeof bannerStatus>, { label: string; tone: string }> = {
  live: { label: "Showing now", tone: "ok" },
  scheduled: { label: "Scheduled", tone: "info" },
  ended: { label: "Ended", tone: "warn" },
  off: { label: "Switched off", tone: "bad" },
};

/** Home banners: what customers see at the top of the app, and where a tap takes them. */
export default function BannersPage() {
  const { api } = useSession();
  const qc = useQueryClient();
  const key = ["banners"];
  const [form, setForm] = useState<BannerForm | null>(null);
  const [problems, setProblems] = useState<Record<string, string>>({});
  const [imageError, setImageError] = useState<string | null>(null);
  const [uploading, setUploading] = useState<string | null>(null);

  const banners = useQuery({
    queryKey: key,
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/admin/banners");
      if (!data) throw new Error("Could not load banners");
      return data.banners;
    },
  });
  // Restaurant names for the target picker.
  const restaurants = useQuery({
    queryKey: ["admin-restaurants-all"],
    queryFn: async () => {
      const { data } = await api.catalog.GET("/v1/admin/restaurants", { params: { query: { limit: 100 } } });
      return data?.restaurants ?? [];
    },
    enabled: form?.targetKind === "restaurant",
    staleTime: 5 * 60_000,
  });

  const refresh = () => qc.invalidateQueries({ queryKey: key });

  const save = useMutation({
    mutationFn: async (f: BannerForm) => {
      const body = toInput(f);
      const res = f.id
        ? await api.catalog.PUT("/v1/admin/banners/{bannerID}", { params: { path: { bannerID: f.id } }, body })
        : await api.catalog.POST("/v1/admin/banners", { body });
      if (res.error) {
        if (res.error.error.fields) setProblems(res.error.error.fields);
        throw new Error(res.error.error.fields ? "Please fix the marked fields." : res.error.error.message);
      }
    },
    onMutate: () => setProblems({}),
    onSuccess: () => {
      setForm(null);
      void refresh();
    },
  });

  // Optimistic: the switch and the order change at once and undo on failure.
  const patchList = async (f: (l: AdminBanner[]) => AdminBanner[]) => {
    await qc.cancelQueries({ queryKey: key });
    const before = qc.getQueryData<AdminBanner[]>(key);
    qc.setQueryData<AdminBanner[]>(key, (l) => (l ? f(l) : l));
    return { before };
  };
  const toggle = useMutation({
    mutationFn: async (b: AdminBanner) => {
      const { error } = await api.catalog.PUT("/v1/admin/banners/{bannerID}", {
        params: { path: { bannerID: b.id } },
        body: { ...toInput(fromBanner(b)), is_active: !b.is_active },
      });
      if (error) throw new Error(error.error.message);
    },
    onMutate: (b) => patchList((l) => l.map((x) => (x.id === b.id ? { ...x, is_active: !x.is_active } : x))),
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: refresh,
  });
  const order = useMutation({
    mutationFn: async (ids: string[]) => {
      const { error } = await api.catalog.PUT("/v1/admin/banners/order", { body: { ids } });
      if (error) throw new Error(error.error.message);
    },
    onMutate: (ids) => patchList((l) => ids.map((id) => l.find((b) => b.id === id)!)),
    onError: (_e, _v, ctx) => qc.setQueryData(key, ctx?.before),
    onSettled: refresh,
  });
  const remove = useMutation({
    mutationFn: async (id: string) => {
      const { error } = await api.catalog.DELETE("/v1/admin/banners/{bannerID}", { params: { path: { bannerID: id } } });
      if (error) throw new Error(error.error.message);
    },
    onSuccess: refresh,
  });

  async function upload(id: string, file: File) {
    setImageError(null);
    if (file.size > 10 * 1024 * 1024) return setImageError(PROBLEMS.size!);
    setUploading(id);
    try {
      const res = await api.raw("catalog", `/v1/admin/banners/${id}/image`, { method: "PUT", headers: { "Content-Type": file.type || "application/octet-stream" }, body: file });
      if (!res.ok) setImageError(PROBLEMS.type!);
      await refresh();
    } catch {
      setImageError("Upload failed. Check your connection and try again.");
    } finally {
      setUploading(null);
    }
  }

  const list = banners.data ?? [];
  const ids = list.map((b) => b.id);
  const move = (i: number, d: -1 | 1) => {
    const next = [...ids];
    [next[i], next[i + d]] = [next[i + d]!, next[i]!];
    order.mutate(next);
  };
  const err = (k: string) => problems[k] && <span className="error">{PROBLEMS[problems[k]!] ?? problems[k]}</span>;
  const kind = TARGET_KINDS.find((k) => k.value === form?.targetKind);

  return (
    <main>
      <h1>Home banners</h1>
      <p className="muted">
        Banners sit at the top of the customer app&apos;s home screen, in this order. A tap opens a restaurant, a collection, a cuisine or a
        search. Set dates to run one for a week; switch it off to hide it at once. Changes show within a minute.
      </p>

      {form ? (
        <form
          className="panel"
          style={{ maxWidth: 640, marginBottom: 16 }}
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate(form);
          }}
        >
          <h2 style={{ marginTop: 0 }}>{form.id ? "Edit banner" : "New banner"}</h2>
          <div className="field">
            <label htmlFor="b-title">Title</label>
            <input id="b-title" autoFocus maxLength={60} value={form.title} placeholder="e.g. Biryani week" onChange={(e) => setForm({ ...form, title: e.target.value })} />
            {err("title")}
          </div>
          <div className="field">
            <label htmlFor="b-sub">Subtitle (optional)</label>
            <input id="b-sub" maxLength={120} value={form.subtitle} placeholder="e.g. The city's best, delivered hot" onChange={(e) => setForm({ ...form, subtitle: e.target.value })} />
            {err("subtitle")}
          </div>
          <div className="field">
            <label htmlFor="b-kind">A tap opens</label>
            <select
              id="b-kind"
              value={form.targetKind}
              onChange={(e) => {
                const k = e.target.value as BannerForm["targetKind"];
                setForm({ ...form, targetKind: k, target: k === "collection" ? "top_rated" : "" });
              }}
            >
              {TARGET_KINDS.map((k) => (
                <option key={k.value} value={k.value}>
                  {k.label}
                </option>
              ))}
            </select>
            <span className="muted">{kind?.hint}</span>
            {err("target_kind")}
          </div>
          <div className="field">
            <label htmlFor="b-target">{kind?.label.replace(/^An? /, "").replace(/^./, (c) => c.toUpperCase())}</label>
            {form.targetKind === "collection" ? (
              <select id="b-target" value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })}>
                {COLLECTIONS.map((c) => (
                  <option key={c.value} value={c.value}>
                    {c.label}
                  </option>
                ))}
              </select>
            ) : form.targetKind === "restaurant" ? (
              <select id="b-target" value={form.target} onChange={(e) => setForm({ ...form, target: e.target.value })}>
                <option value="">Choose a restaurant…</option>
                {(restaurants.data ?? []).map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name} · {r.area}
                  </option>
                ))}
              </select>
            ) : (
              <input id="b-target" maxLength={80} value={form.target} placeholder={form.targetKind === "cuisine" ? "e.g. biryani" : "e.g. rolls"} onChange={(e) => setForm({ ...form, target: e.target.value })} />
            )}
            {err("target")}
          </div>
          <div className="row">
            <div className="field">
              <label htmlFor="b-start">Starts (optional)</label>
              <input id="b-start" type="datetime-local" value={form.startsAt} onChange={(e) => setForm({ ...form, startsAt: e.target.value })} />
            </div>
            <div className="field">
              <label htmlFor="b-end">Ends (optional)</label>
              <input id="b-end" type="datetime-local" value={form.endsAt} onChange={(e) => setForm({ ...form, endsAt: e.target.value })} />
              {err("ends_at")}
            </div>
          </div>
          <label className="row" style={{ marginBottom: 14 }}>
            <input type="checkbox" checked={form.isActive} onChange={(e) => setForm({ ...form, isActive: e.target.checked })} />
            Switched on
          </label>
          {!form.id && <p className="muted">Save first, then add a picture. Without one the banner shows its title on the brand colour.</p>}
          {save.isError && <ErrorNote error={save.error} />}
          <div className="row">
            <button className="btn btn-primary" disabled={save.isPending}>
              {save.isPending ? "Saving…" : form.id ? "Save changes" : "Add banner"}
            </button>
            <button type="button" className="btn" onClick={() => (setForm(null), setProblems({}))}>
              Cancel
            </button>
          </div>
        </form>
      ) : (
        <button className="btn btn-primary" style={{ marginBottom: 16 }} onClick={() => setForm(emptyBanner)}>
          + New banner
        </button>
      )}

      {banners.isLoading && <p className="muted">Loading…</p>}
      {banners.isError && <ErrorNote error={banners.error} />}
      {(toggle.isError || order.isError || remove.isError) && <ErrorNote error={(toggle.error ?? order.error ?? remove.error)!} />}
      {imageError && <ErrorNote error={new Error(imageError)} />}
      {!banners.isLoading && list.length === 0 && <Empty>No banners yet. Customers see collections and cuisines at the top instead.</Empty>}

      <ul className="banner-list">
        {list.map((b, i) => {
          const st = STATUS[bannerStatus(b)];
          const target =
            b.target_kind === "collection"
              ? `the “${COLLECTIONS.find((c) => c.value === b.target)?.label ?? b.target}” list`
              : b.target_kind === "restaurant"
                ? "a restaurant"
                : `${b.target_kind} “${b.target}”`;
          return (
            <li key={b.id} className="panel banner-item">
              <div className="banner-preview" style={b.image_url ? { backgroundImage: `url(${b.image_url})` } : undefined}>
                <strong>{b.title}</strong>
                {b.subtitle && <span>{b.subtitle}</span>}
              </div>
              <div className="banner-info">
                <div className="row">
                  <span className={`pill pill-${st.tone}`}>{st.label}</span>
                  <span className="muted">Opens {target}</span>
                </div>
                <p className="muted" style={{ margin: "6px 0" }}>
                  {b.starts_at ? `From ${when(b.starts_at)}` : "No start date"} · {b.ends_at ? `until ${when(b.ends_at)}` : "no end date"}
                </p>
                <div className="row">
                  <button className="btn btn-small" onClick={() => toggle.mutate(b)}>
                    {b.is_active ? "Switch off" : "Switch on"}
                  </button>
                  <button className="btn btn-small" onClick={() => (setForm(fromBanner(b)), setProblems({}))}>
                    Edit
                  </button>
                  <label className="btn btn-small">
                    {uploading === b.id ? "Uploading…" : b.image_url ? "Change picture" : "Add picture"}
                    <input
                      type="file"
                      accept="image/jpeg,image/png,image/webp"
                      className="sr-only"
                      disabled={uploading === b.id}
                      onChange={(e) => {
                        const f = e.target.files?.[0];
                        if (f) void upload(b.id, f);
                        e.target.value = "";
                      }}
                    />
                  </label>
                  <button className="btn btn-small" disabled={i === 0} aria-label={`Move ${b.title} up`} onClick={() => move(i, -1)}>
                    ↑
                  </button>
                  <button className="btn btn-small" disabled={i === list.length - 1} aria-label={`Move ${b.title} down`} onClick={() => move(i, 1)}>
                    ↓
                  </button>
                  <button
                    className="btn btn-small btn-danger"
                    onClick={() => {
                      if (confirm(`Delete the banner “${b.title}”?`)) remove.mutate(b.id);
                    }}
                  >
                    Delete
                  </button>
                </div>
              </div>
            </li>
          );
        })}
      </ul>
    </main>
  );
}
