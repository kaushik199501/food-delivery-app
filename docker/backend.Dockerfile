# Every backend binary in one small image; compose picks which one to run.
# Build from the repo root: docker build -f docker/backend.Dockerfile .
# Compiles on your own processor, so building for the x86 server is fast on a Mac.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
# The optional "ca" secret is for networks behind a TLS-inspecting proxy:
#   docker build --secret id=ca,src=/path/to/ca.crt ...
RUN --mount=type=secret,id=ca,required=false \
    if [ -f /run/secrets/ca ]; then export SSL_CERT_FILE=/run/secrets/ca; fi; \
    go mod download
COPY backend/ ./
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM migrate/migrate:v4.18.3 AS migrate

FROM alpine:3.22
RUN adduser -D -u 10001 app && mkdir -p /data/blobs && chown app /data/blobs
COPY --from=migrate /usr/local/bin/migrate /usr/local/bin/migrate
COPY --from=build /out/ /usr/local/bin/
COPY backend/db/migrations /migrations
USER app
