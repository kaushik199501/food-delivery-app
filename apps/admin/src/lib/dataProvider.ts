import type { Api } from "@fd/api-client";
import type { BaseRecord, DataProvider, HttpError } from "@refinedev/core";

import { listParams, totalFor } from "./listParams";

/** The API's error body as a Refine HttpError, so screens show its message. */
function fail(status: number, body: unknown): never {
  const e = (body as { error?: { code?: string; message?: string } })?.error;
  const err: HttpError = {
    message: e?.message ?? "Something went wrong",
    statusCode: status,
    errors: { code: e?.code ?? "" } as never,
  };
  throw err;
}

type Res<T> = { data?: T; error?: unknown; response: Response };
async function must<T>(p: Promise<Res<T>>): Promise<T> {
  const { data, error, response } = await p;
  if (error || data === undefined) fail(response.status, error);
  return data;
}

/**
 * Resources:
 *   orders       list/show            orders service
 *   restaurants  list/show            catalog (show = public page with menu)
 *   users        list, update status  identity (riders = users filtered by role)
 *   settings     show/update          "pricing", "safeguards", "support", "ratings", "risk" and "restaurant_ops" (orders), "dispatch", "rider_rules" and "rider_levels" (dispatch), "rider_pay" (ledger)
 */
export function makeDataProvider(api: Api): DataProvider {
  return {
    getApiUrl: () => "",

    async getList({ resource, pagination, filters }) {
      const query = listParams(pagination, filters);
      const done = <T extends BaseRecord>(rows: T[], more: boolean) => ({
        data: rows as never[],
        total: totalFor(pagination, rows.length, more),
      });
      switch (resource) {
        case "orders": {
          const d = await must(
            api.orders.GET("/v1/admin/orders", {
              params: { query: query as never },
              cache: "no-store",
            }),
          );
          return done(d.orders, d.has_more);
        }
        case "restaurants": {
          const d = await must(
            api.catalog.GET("/v1/admin/restaurants", {
              params: { query: query as never },
              cache: "no-store",
            }),
          );
          return done(d.restaurants, d.has_more);
        }
        case "users": {
          const d = await must(
            api.identity.GET("/v1/admin/users", {
              params: { query: query as never },
              cache: "no-store",
            }),
          );
          return done(d.users, d.has_more);
        }
      }
      throw new Error(`no list for ${resource}`);
    },

    async getOne({ resource, id }) {
      const sid = String(id);
      switch (resource) {
        case "orders":
          return {
            data: (await must(
              api.orders.GET("/v1/orders/{id}", {
                params: { path: { id: sid } },
                cache: "no-store",
              }),
            )) as never,
          };
        case "restaurants": {
          const page = await must(
            api.catalog.GET("/v1/restaurants/{id}", {
              params: { path: { id: sid } },
              cache: "no-store",
            }),
          );
          return { data: { id: sid, ...page } as never };
        }
        case "settings":
          if (sid === "pricing")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.GET("/v1/admin/settings/pricing", {
                    cache: "no-store",
                  }),
                )),
              } as never,
            };
          if (sid === "safeguards")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.GET("/v1/admin/settings/safeguards", {
                    cache: "no-store",
                  }),
                )),
              } as never,
            };
          if (sid === "support")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.GET("/v1/admin/settings/support", {
                    cache: "no-store",
                  }),
                )),
              } as never,
            };
          if (sid === "risk")
            return {
              data: {
                id: sid,
                ...(await must(api.orders.GET("/v1/admin/settings/risk", { cache: "no-store" }))),
              } as never,
            };
          if (sid === "restaurant_ops")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.GET("/v1/admin/settings/restaurant-ops", {
                    cache: "no-store",
                  }),
                )),
              } as never,
            };
          if (sid === "ratings")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.GET("/v1/admin/settings/ratings", {
                    cache: "no-store",
                  }),
                )),
              } as never,
            };
          if (sid === "dispatch")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.dispatch.GET("/v1/dispatch/admin/settings", {
                    cache: "no-store",
                  }),
                )),
              } as never,
            };
          if (sid === "rider_rules")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.dispatch.GET("/v1/dispatch/admin/rider-rules", {
                    cache: "no-store",
                  }),
                )),
              } as never,
            };
          if (sid === "rider_pay")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.ledger.GET("/v1/ledger/admin/rider-pay", {
                    cache: "no-store",
                  }),
                )),
              } as never,
            };
          if (sid === "rider_levels")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.dispatch.GET("/v1/dispatch/admin/rider-levels", {
                    cache: "no-store",
                  }),
                )),
              } as never,
            };
      }
      throw new Error(`no record ${resource}/${sid}`);
    },

    async update({ resource, id, variables }) {
      const sid = String(id);
      const v = variables as Record<string, unknown>;
      switch (resource) {
        case "users":
          return {
            data: {
              id: sid,
              ...(await must(
                api.identity.PUT("/v1/admin/users/{id}/status", {
                  params: { path: { id: sid } },
                  body: { status: v.status as "active" | "disabled" },
                }),
              )),
            } as never,
          };
        case "restaurants":
          return {
            data: {
              id: sid,
              ...(await must(
                api.catalog.PUT("/v1/restaurants/{id}/accepting-orders", {
                  params: { path: { id: sid } },
                  body: { accepting: Boolean(v.accepting) },
                }),
              )),
            } as never,
          };
        case "settings": {
          const { id: _ignored, ...body } = v;
          void _ignored;
          if (sid === "pricing")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.PUT("/v1/admin/settings/pricing", {
                    body: body as never,
                  }),
                )),
              } as never,
            };
          if (sid === "safeguards")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.PUT("/v1/admin/settings/safeguards", {
                    body: body as never,
                  }),
                )),
              } as never,
            };
          if (sid === "support")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.PUT("/v1/admin/settings/support", {
                    body: body as never,
                  }),
                )),
              } as never,
            };
          if (sid === "risk")
            return {
              data: {
                id: sid,
                ...(await must(api.orders.PUT("/v1/admin/settings/risk", { body: body as never }))),
              } as never,
            };
          if (sid === "restaurant_ops")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.PUT("/v1/admin/settings/restaurant-ops", {
                    body: body as never,
                  }),
                )),
              } as never,
            };
          if (sid === "ratings")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.orders.PUT("/v1/admin/settings/ratings", {
                    body: body as never,
                  }),
                )),
              } as never,
            };
          if (sid === "dispatch")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.dispatch.PUT("/v1/dispatch/admin/settings", {
                    body: body as never,
                  }),
                )),
              } as never,
            };
          if (sid === "rider_rules")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.dispatch.PUT("/v1/dispatch/admin/rider-rules", {
                    body: body as never,
                  }),
                )),
              } as never,
            };
          if (sid === "rider_pay")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.ledger.PUT("/v1/ledger/admin/rider-pay", {
                    body: body as never,
                  }),
                )),
              } as never,
            };
          if (sid === "rider_levels")
            return {
              data: {
                id: sid,
                ...(await must(
                  api.dispatch.PUT("/v1/dispatch/admin/rider-levels", {
                    body: body as never,
                  }),
                )),
              } as never,
            };
        }
      }
      throw new Error(`can't update ${resource}/${sid}`);
    },

    create: () => Promise.reject(new Error("not supported")),
    deleteOne: () => Promise.reject(new Error("not supported")),
  };
}
