import { createSessionRoutes } from "@fd/web-auth/server";

const session = createSessionRoutes({
  identityUrl: process.env.IDENTITY_URL ?? "http://localhost:8082",
  app: "customer",
  secure: process.env.SESSION_COOKIE_SECURE !== "false",
});

export async function POST(req: Request, ctx: { params: Promise<{ action: string }> }) {
  const { action } = await ctx.params;
  return session.handle(req, action);
}
