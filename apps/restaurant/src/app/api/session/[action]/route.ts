import { createSessionRoutes } from "@fd/web-auth/server";

// Login, 2FA, refresh and logout. The refresh token never reaches the page.
const session = createSessionRoutes({
  identityUrl: process.env.IDENTITY_URL ?? "http://localhost:8082",
  app: "restaurant",
  secure: process.env.SESSION_COOKIE_SECURE !== "false",
});

export async function POST(req: Request, ctx: { params: Promise<{ action: string }> }) {
  const { action } = await ctx.params;
  return session.handle(req, action);
}
