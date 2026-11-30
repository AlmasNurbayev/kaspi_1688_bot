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

# Tokens come from the environment (env_file in compose). Settings live in a
# JSON file the bot owns: created with defaults on first start, rewritten on
# /set, never shipped in the image — so pulling a new image keeps them.
# Mount the directory (not the single file): the file is replaced by rename.
# On the host the directory must be writable by uid 10001.
ENV SETTINGS_PATH=/app/data/settings.json
VOLUME ["/app/data"]

USER bot:bot
ENTRYPOINT ["/app/bot"]
