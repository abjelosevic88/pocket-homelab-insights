# syntax=docker/dockerfile:1.7
# Pocket Insights breaks the Pocket template on purpose: the embedded DuckDB
# engine needs cgo and glibc, so this image is built with CGO_ENABLED=1 on
# Debian (not Alpine/musl), for linux/amd64 only.

# ---------- 1. build the web UI ----------
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN cd src/pocket-ui && sha256sum -c SHA256SUMS
RUN npm run build

# ---------- 2. build the Go binary (cgo, glibc, amd64) ----------
FROM golang:1.26-trixie AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
COPY third_party/pocket-core ./third_party/pocket-core
RUN cd third_party/pocket-core && sha256sum -c SHA256SUMS
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/pocket-insights ./cmd/pocket-insights

# ---------- 3. runtime (the same Debian release as the builder: same glibc) ----------
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata curl libstdc++6 \
 && rm -rf /var/lib/apt/lists/* \
 && groupadd -g 1000 app && useradd -u 1000 -g app -d /data -M -s /usr/sbin/nologin app \
 && mkdir -p /data && chown app:app /data
COPY --from=build /out/pocket-insights /usr/local/bin/pocket-insights
ENV DATA_DIR=/data PORT=8080 HOST=0.0.0.0
VOLUME ["/data"]
EXPOSE 8080
USER app
WORKDIR /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD curl -fsS http://localhost:8080/healthz || exit 1
LABEL org.opencontainers.image.title="Pocket Insights" \
      org.opencontainers.image.description="Your Pocket apps, read together: views across apps that you can check against the original records. First view: car costs from Garage and Money, counted once." \
      org.opencontainers.image.source="https://github.com/abjelosevic88/pocket-homelab-insights" \
      org.opencontainers.image.licenses="MIT"
ENTRYPOINT ["pocket-insights"]
