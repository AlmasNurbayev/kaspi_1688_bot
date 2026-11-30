# syntax=docker/dockerfile:1

# ---- build ----
FROM golang:1.27.4-alpine AS build
WORKDIR /src

# The image already has the toolchain go.mod asks for; never download another.
ENV CGO_ENABLED=0 GOOS=linux GOTOOLCHAIN=local

# Dependencies first for layer caching (go.sum appears once deps are added).
COPY go.mod go.sum* ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/bot ./cmd/bot

# ---- runtime ----
FROM alpine:3.24.4

# curl — for debugging from inside the container; tzdata — for TZ below.
RUN apk add --no-cache ca-certificates curl tzdata \
    && addgroup -S -g 10001 bot \
    && adduser -S -D -H -u 10001 -G bot bot \
    && mkdir -p /app/data && chown bot:bot /app/data

# Kazakhstan, UTC+5 (log timestamps; NBK rates are requested by Almaty date anyway).
ENV TZ=Asia/Almaty

WORKDIR /app
COPY --from=build /out/bot /app/bot

# The bot reads settings from this file and rewrites it on /set. Mount the
# directory (not the single file): the file is replaced atomically by rename.
# On the host the directory must be writable by uid 10001.
ENV DOTENV_PATH=/app/data/.env
VOLUME ["/app/data"]

USER bot:bot
ENTRYPOINT ["/app/bot"]
