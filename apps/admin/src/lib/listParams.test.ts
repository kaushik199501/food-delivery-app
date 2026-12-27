import { describe, expect, it } from "vitest";

import { listParams, totalFor } from "./listParams";

describe("list params", () => {
  it("maps page and filters to limit, offset and query", () => {
    expect(
      listParams({ currentPage: 3, pageSize: 20 }, [
        { field: "status", operator: "eq", value: "placed" },
        { field: "code", operator: "eq", value: "  ABC-123 " },
        { field: "q", operator: "contains", value: "" },
      ]),
    ).toEqual({ limit: 20, offset: 40, status: "placed", code: "ABC-123" });
    expect(listParams(undefined, undefined)).toEqual({ limit: 25, offset: 0 });
  });

  it("reports one more row when there is a next page", () => {
    expect(totalFor({ currentPage: 2, pageSize: 25 }, 25, true)).toBe(51);
    expect(totalFor({ currentPage: 2, pageSize: 25 }, 7, false)).toBe(32);
  });
});
