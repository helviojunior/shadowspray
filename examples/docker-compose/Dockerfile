# syntax=docker/dockerfile:1
#
# Builds ShadowSpray from source: the front-end is compiled and sealed into the
# obfuscated blob, then embedded by the Go build (per-build pepper + version via
# -ldflags). The result is a single static binary.

# --------------------------------------------------------------------------
# Stage 1 — front-end (Vite build -> dist)
# --------------------------------------------------------------------------
FROM node:22-alpine AS frontend
WORKDIR /app
COPY frontend/package.json frontend/package-lock.json* ./
RUN if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; \
    else npm install --no-audit --no-fund; fi
COPY frontend/ ./
RUN npm run build

# --------------------------------------------------------------------------
# Stage 2 — Go binary (assetpack seals the front-end; ldflags inject the
# per-build pepper and the version)
# --------------------------------------------------------------------------
FROM golang:1.26-alpine AS builder
RUN apk add --no-cache git ca-certificates
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /app/dist ./frontend/dist
ARG VERSION=dev
RUN set -eux; \
    PEPPER=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n'); \
    go run ./tools/assetpack -in ./frontend/dist -out ./pkg/assets/bundle.bin -pepper "$PEPPER"; \
    GITHASH=$(git rev-parse --short HEAD 2>/dev/null || echo docker); \
    CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w \
        -X=github.com/helviojunior/shadowspray/internal/version.Version=${VERSION} \
        -X=github.com/helviojunior/shadowspray/internal/version.GitHash=${GITHASH} \
        -X=github.com/helviojunior/shadowspray/pkg/assets/bundle.BuildPepper=${PEPPER}" \
      -o /out/shadowspray .

# --------------------------------------------------------------------------
# Stage 3 — runtime
# --------------------------------------------------------------------------
FROM alpine:3.20 AS run
RUN apk add --no-cache ca-certificates wget
COPY --from=builder /out/shadowspray /usr/local/sbin/shadowspray

# State (SQLite, TLS, users) lives in the working directory (default). The
# external-dependency cache lives in ~/.shadowspray (HOME = /root), shared
# across restarts via a volume.
WORKDIR /data
ENV SHADOWSPRAY_BIND=0.0.0.0 \
    SHADOWSPRAY_PORT=8443
EXPOSE 8443
VOLUME ["/data", "/root/.shadowspray"]

# Generic CLI image: the entrypoint is the binary, with no default sub-command,
# so any invocation works out of the box, e.g.
#   docker run --rm m4v3r1ckbr/shadowspray version
#   docker run --rm m4v3r1ckbr/shadowspray add-user alice
#   docker run -p 8443:8443 m4v3r1ckbr/shadowspray web --env
# Bare `docker run` prints the usage help. The compose files set `command`
# to start the web server (see docker-compose.yml). To get a shell for
# debugging, override the entrypoint: `docker run --entrypoint sh ...`.
ENTRYPOINT ["shadowspray"]
