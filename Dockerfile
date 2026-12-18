# Stage 1: Build Svelte 5 + TypeScript + MapLibre frontend
FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci || npm install
COPY web/ ./
RUN npm run build

# Stage 2: Build pure-Go static binary (CGO_ENABLED=0) with embedded frontend & Natural Earth polygons
FROM golang:1.26-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-builder /src/cmd/gpx-atlas/dist ./cmd/gpx-atlas/dist
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/gpx-atlas ./cmd/gpx-atlas

# Stage 3: Minimal runtime image (~30 MB), compatible with Synology `user: "1027:65536"`
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget \
    && mkdir -p /data/gpx/_drafts /data/db /data/cache /data/import /data/shared \
    && chmod -R 0777 /data
WORKDIR /app
COPY --from=go-builder /out/gpx-atlas /usr/local/bin/gpx-atlas

ENV ADDR=0.0.0.0:8080 \
    GPX_DIR=/data/gpx \
    DB_DIR=/data/db \
    CACHE_DIR=/data/cache \
    IMPORT_DIR=/data/import \
    SHARE_DIR=/data/shared

VOLUME ["/data/gpx", "/data/db", "/data/cache", "/data/import", "/data/shared"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null 2>&1 || exit 1

ENTRYPOINT ["/usr/local/bin/gpx-atlas"]
