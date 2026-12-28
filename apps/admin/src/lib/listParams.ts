import type { CrudFilter, Pagination } from "@refinedev/core";

/** Turns Refine's page and filters into our APIs' limit/offset and query params. */
export function listParams(pagination: Pagination | undefined, filters: CrudFilter[] | undefined) {
  const pageSize = pagination?.pageSize ?? 25;
  const page = pagination?.currentPage ?? 1;
  const query: Record<string, string | number> = { limit: pageSize, offset: (page - 1) * pageSize };
  for (const f of filters ?? []) {
    if (!("field" in f)) continue;
    const v = f.value;
    if (v === undefined || v === null || v === "") continue;
    query[f.field] = String(v).trim();
  }
  return query;
}

/**
 * Our lists return has_more instead of a total count (no COUNT(*) on big
 * tables). Refine wants a total, so report one more page when there is one.
 */
export function totalFor(pagination: Pagination | undefined, shown: number, hasMore: boolean): number {
  const pageSize = pagination?.pageSize ?? 25;
  const offset = ((pagination?.currentPage ?? 1) - 1) * pageSize;
  return offset + shown + (hasMore ? 1 : 0);
}
