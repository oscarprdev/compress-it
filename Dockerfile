# compress-it: one image that serves the page and the compression API.

# 1. Build the static Astro page.
FROM node:26-alpine AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
ENV ASTRO_TELEMETRY_DISABLED=1
RUN npm run build

# 2. Build a static Go binary. "nodynamic" skips looking for system libwebp
# and libavif, so WebP and AVIF always use the bundled WASM encoders.
FROM golang:1.26.12-alpine AS api
WORKDIR /api
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -tags nodynamic -trimpath -ldflags="-s -w" -o /out/compress-it ./cmd/server

# 3. Small runtime with ffmpeg for video and audio.
FROM alpine:3.22
RUN apk add --no-cache ffmpeg ca-certificates \
  && adduser -D -H app
WORKDIR /app
COPY --from=api /out/compress-it ./compress-it
COPY --from=web /web/dist ./public

ENV STATIC_DIR=/app/public \
    PORT=8080
USER app
EXPOSE 8080
ENTRYPOINT ["/app/compress-it"]
