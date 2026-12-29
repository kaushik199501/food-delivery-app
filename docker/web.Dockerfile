# A Next.js app from apps/<APP> (restaurant, admin or web), as a standalone server.
# Build from the repo root: docker build -f docker/web.Dockerfile --build-arg APP=restaurant .
FROM node:22-alpine AS build
ARG APP
RUN test -n "$APP" && corepack enable
WORKDIR /repo
COPY . .
RUN --mount=type=secret,id=ca,required=false \
    if [ -f /run/secrets/ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/ca; fi; \
    pnpm install --frozen-lockfile --filter "@fd/${APP}..."
# Browser-visible URLs are fixed at build time. The defaults suit a laptop.
ARG NEXT_PUBLIC_IDENTITY_URL=http://localhost:8082
ARG NEXT_PUBLIC_CATALOG_URL=http://localhost:8081
ARG NEXT_PUBLIC_ORDERS_URL=http://localhost:8083
ARG NEXT_PUBLIC_DISPATCH_URL=http://localhost:8084
ARG NEXT_PUBLIC_REALTIME_URL=http://localhost:8085
ARG NEXT_PUBLIC_LEDGER_URL=http://localhost:8086
ARG NEXT_PUBLIC_NOTIFY_URL=http://localhost:8087
# Used by the customer website only.
ARG NEXT_PUBLIC_PARTNER_URL=http://localhost:3000/join
ARG NEXT_PUBLIC_BRAND=
ENV NEXT_TELEMETRY_DISABLED=1 NEXT_OUTPUT=standalone
RUN pnpm --filter "@fd/${APP}" build \
 && mkdir -p /out && cp -r "apps/${APP}/.next/standalone/." /out/ \
 && cp -r "apps/${APP}/.next/static" "/out/apps/${APP}/.next/static"

FROM node:22-alpine
ARG APP
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 APP_DIR=apps/${APP}
WORKDIR /app
COPY --from=build --chown=node:node /out/ ./
USER node
CMD ["sh", "-c", "exec node \"$APP_DIR/server.js\""]
