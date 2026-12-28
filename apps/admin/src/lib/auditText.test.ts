import { describe, expect, it } from "vitest";

import { describeAudit } from "./auditText";

describe("audit text", () => {
  it("names common changes", () => {
    expect(describeAudit({ method: "POST", path: "/v1/admin/orders/x/refund" })).toBe("Refunded an order");
    expect(describeAudit({ method: "PUT", path: "/v1/admin/staff/x/roles" })).toBe("Changed a colleague's areas");
    expect(describeAudit({ method: "DELETE", path: "/v1/admin/zones/z" })).toBe("Changed delivery zones");
    expect(describeAudit({ method: "POST", path: "/v1/dispatch/admin/riders/r/deposits" })).toBe("Recorded a rider's cash deposit");
    expect(describeAudit({ method: "PATCH", path: "/v1/other" })).toBe("PATCH /v1/other");
  });
});
