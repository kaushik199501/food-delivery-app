# One image with every backend binary; compose.yml picks which one to run.
# Build from the repo root: docker build -f deploy/Dockerfile .
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM migrate/migrate:v4.18.3 AS migrate

FROM alpine:3.22
RUN adduser -D -u 10001 app
COPY --from=migrate /usr/local/bin/migrate /usr/local/bin/migrate
COPY --from=build /out/ /usr/local/bin/
COPY backend/db/migrations /migrations
USER app
