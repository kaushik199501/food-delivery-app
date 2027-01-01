import type { Group } from "@fd/api-client";
import { firstName, groupCart, groupSync, isLiveGroup } from "@fd/customer-core/group";
import { isOpenStatus } from "@fd/customer-core/orderKinds";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { router, usePathname } from "expo-router";
import { useEffect, useMemo } from "react";
import { io } from "socket.io-client";
import { create } from "zustand";

import { useCart } from "./cart";
import { config } from "./config";
import { api, useSession } from "./session";

const key = (code: string) => ["group", code];

/** Something the server refused while saving your dishes, for whichever screen is open. */
export const useGroupProblem = create<{ error: unknown }>(() => ({ error: null }));

/** An error that keeps the server's answer, for errorKey. */
export type Refused = Error & { body?: { error: { code: string } } };
function refuse(body: { error: { code: string; message: string } }): never {
  throw Object.assign(new Error(body.error.message), { body });
}

export function useGroup(code: string | undefined) {
  return useQuery({
    queryKey: key(code ?? ""),
    enabled: !!code,
    retry: (n, e) => (e as Refused).body?.error.code !== "group_not_found" && n < 2,
    // Pushes do the work; this is the safety net.
    refetchInterval: (q) => {
      const g = q.state.data;
      return !g || isLiveGroup(g) || (g.order && isOpenStatus(g.order.status)) ? 15_000 : false;
    },
    queryFn: async (): Promise<Group> => {
      const { data, error } = await api.orders.GET("/v1/groups/{code}", { params: { path: { code: code! } } });
      if (error) refuse(error);
      return data;
    },
  });
}

/** Refreshes a group the moment anyone changes it. */
export function useGroupLive(code: string | undefined) {
  const qc = useQueryClient();
  const signedIn = useSession((s) => s.tokens !== null);
  useEffect(() => {
    if (!code || !signedIn) return;
    const socket = io(config.realtimeUrl, {
      auth: (cb) => cb({ token: useSession.getState().tokens?.access_token ?? "" }),
      transports: ["websocket"],
    });
    const refresh = () => void qc.invalidateQueries({ queryKey: ["group"] });
    socket.on("connect", refresh);
    socket.on("group:changed", refresh);
    return () => {
      socket.disconnect();
    };
  }, [code, signedIn, qc]);
}

/** Mounted once: while you are in a group, keeps your cart and your part of it the same. */
export function GroupHost() {
  const qc = useQueryClient();
  const path = usePathname();
  const code = useCart((s) => s.group);
  const group = useGroup(code).data;
  useGroupLive(code);

  const sync = useMemo(
    () =>
      groupSync({
        cart: () => useCart.getState(),
        setCart: (s) => useCart.getState().replace(s),
        onGroup: (g) => qc.setQueryData(key(g.code), g),
        onProblem: (error) => useGroupProblem.setState({ error }),
        load: async (c) => (await api.orders.GET("/v1/groups/{code}", { params: { path: { code: c } } })).data ?? null,
        save: async (c, lines) => {
          useGroupProblem.setState({ error: null });
          const { data, error } = await api.orders.PUT("/v1/groups/{code}/lines", { params: { path: { code: c } }, body: { lines } });
          return data ? { group: data } : { error };
        },
      }),
    [qc],
  );
  useEffect(() => useCart.subscribe(() => sync.changed()), [sync]);
  useEffect(() => {
    if (!group) return;
    sync.received(group);
    // The host has ordered: show everyone how it's going.
    if (group.status === "ordered" && !group.is_host && path !== `/group/${group.code}`) router.push({ pathname: "/group/[code]", params: { code: group.code } });
  }, [group, sync]);
  return null;
}

/** The first name on your account, to start or join a group with. */
export function useMyName() {
  return useQuery({
    queryKey: ["me", "name"],
    staleTime: Infinity,
    queryFn: async () => firstName((await api.identity.GET("/v1/me", {})).data?.full_name),
  });
}

/** Puts a new group in the cart and on screen. */
export function useEnterGroup() {
  const qc = useQueryClient();
  return (g: Group) => {
    qc.setQueryData(key(g.code), g);
    useCart.getState().replace(groupCart(g));
  };
}

type Action = { do: "join"; name: string } | { do: "done"; done: boolean } | { do: "lock"; locked: boolean } | { do: "cancel" } | { do: "leave"; person: string };

/** Everything a person can do to a group. The answer is the new group, shown at once. */
export function useGroupActions(code: string) {
  const qc = useQueryClient();
  const enter = useEnterGroup();
  const at = { params: { path: { code } } };
  return useMutation({
    mutationFn: async (a: Action) => {
      const { data, error } =
        a.do === "join"
          ? await api.orders.POST("/v1/groups/{code}/join", { ...at, body: { name: a.name } })
          : a.do === "done"
            ? await api.orders.PUT("/v1/groups/{code}/done", { ...at, body: { done: a.done } })
            : a.do === "lock"
              ? await api.orders.PUT("/v1/groups/{code}/lock", { ...at, body: { locked: a.locked } })
              : a.do === "cancel"
                ? await api.orders.DELETE("/v1/groups/{code}", at)
                : await api.orders.DELETE("/v1/groups/{code}/people/{personID}", { params: { path: { code, personID: a.person } } });
      if (error) refuse(error);
      return data;
    },
    onMutate: async (a) => {
      await qc.cancelQueries({ queryKey: key(code) });
      const prev = qc.getQueryData<Group>(key(code));
      if (prev && a.do === "done") qc.setQueryData<Group>(key(code), { ...prev, people: prev.people.map((p) => (p.is_me ? { ...p, done: a.done } : p)) });
      if (prev && a.do === "leave") qc.setQueryData<Group>(key(code), { ...prev, people: prev.people.filter((p) => p.id !== a.person) });
      return { prev };
    },
    onError: (_e, _a, ctx) => ctx?.prev && qc.setQueryData(key(code), ctx.prev),
    onSuccess: (g, a) => {
      if (a.do === "join") return enter(g);
      qc.setQueryData(key(code), g);
      if (a.do === "leave" && !g.joined && useCart.getState().group === code) useCart.getState().clear();
    },
  });
}
