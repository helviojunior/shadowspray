# ShadowSpray with Docker Compose

Run [ShadowSpray](https://github.com/helviojunior/shadowspray) in a container.
The image is **built from source** (front-end + Go binary, see `Dockerfile`), and
the app is configured entirely through `SHADOWSPRAY_*` environment variables
(`shadowspray web --env`).

Because ShadowSpray drives its sprayer containers through a Docker daemon, this
stack ships a nested **Docker-in-Docker** (`dind`) service: every spray container
runs inside that nested daemon, so **no host Docker socket is exposed**.

## Quick start

```bash
cp .env.example .env     # edit if you like
docker compose up -d --build
docker compose logs -f shadowspray   # grab the generated admin password (see below)
```

Then open **https://localhost:8443** (self-signed certificate → accept the
one-time browser warning). With `SHADOWSPRAY_NO_TLS=true` the URL is
**http://localhost:8443** instead.

After it is up, add a Docker host in the UI (type **local**, endpoint left
blank) — it resolves to the nested `dind` daemon automatically, and sprays run
there.

### First-run credentials

On the first start, with an empty data volume, ShadowSpray creates an **`admin`**
account with a random password and a self-signed certificate. The password is
printed **once** to the logs — copy it from:

```bash
docker compose logs shadowspray | grep -A1 'user'
```

It is stored (hashed) in the `shadowspray-data` volume, so it keeps working on
later starts. Manage users with
`docker compose exec shadowspray shadowspray add-user <name>`.

## Configuration

Copy `.env.example` to `.env` and adjust. All values have defaults, so an empty
`.env` works.

| Variable                   | Default     | Scope     | Meaning                                                                          |
| -------------------------- | ----------- | --------- | -------------------------------------------------------------------------------- |
| `SHADOWSPRAY_NO_TLS`       | `false`     | container | Serve http and drop the browser to the **obfuscated** channel (not encryption).  |
| `SHADOWSPRAY_YES`          | `true`      | container | Skip the interactive `--no-tls` confirmation (the container has no TTY).          |
| `SHADOWSPRAY_VERSION`      | `dev`       | build     | App version baked in; also picks the GitHub release for sprayer deps (`dev`=main).|
| `SHADOWSPRAY_TRUSTED_PROXY`| *(empty)*   | container | Reverse-proxy CIDRs whose `X-Forwarded-For` / `X-Real-IP` are trusted.            |
| `SHADOWSPRAY_BIND`         | `127.0.0.1` | host      | Interface the port is published on (`0.0.0.0` to expose on the network).          |
| `SHADOWSPRAY_PORT`         | `8443`      | host      | Host port (the container always listens on `8443`).                              |

The **container** variables reach the app through `shadowspray web --env`; the
**host** and **build** variables only shape the compose file. Any other `web`
flag can be set the same way — add `SHADOWSPRAY_<FLAG>=...` to the service
`environment` and it is picked up by `--env` (see the main
[README](../../README.md)).

## How it works

- **`Dockerfile`** (three stages, builds from source):
  - *frontend* (`node:22-alpine`) — `npm run build` compiles the React/Vite
    front-end into `dist`.
  - *builder* (`golang:1.26-alpine`) — seals the front-end into the obfuscated
    asset bundle (a per-build pepper) and compiles the single static Go binary,
    injecting the version and git hash via `-ldflags`.
  - *run* (`alpine:3.20`) — sets the container defaults (`SHADOWSPRAY_BIND=0.0.0.0`,
    `SHADOWSPRAY_PORT=8443`) and runs `shadowspray web --env`.
- **`dind` service** — a privileged `docker:27-dind` daemon on the internal
  network. The app points at it with `DOCKER_HOST=tcp://dind:2375`, so sprayer
  containers are created inside the nested daemon rather than on the host.
- **Volumes:**
  - `shadowspray-data` → `/data` — app **state**: SQLite database, TLS
    certificate, sessions, users. Persisting this keeps your data and admin login
    across restarts.
  - `shadowspray-home` → `/root/.shadowspray` — the **downloaded-dependency
    cache** (sprayer image build context, external deps), reused across restarts.
  - `dind-data` → `/var/lib/docker` — the nested daemon's images and containers.

## Common tasks

```bash
# Follow logs
docker compose logs -f shadowspray

# Stop / start
docker compose down
docker compose up -d

# Rebuild at a pinned version (also selects the sprayer-deps release)
SHADOWSPRAY_VERSION=v1.2.3 docker compose up -d --build

# Force a clean rebuild from scratch
docker compose build --no-cache && docker compose up -d
```

## Notes

- **Privileged dind:** Docker-in-Docker requires the `dind` service to run
  `privileged: true`. It is kept on an internal bridge network and its daemon
  port is never published — only ShadowSpray reaches it.
- **TLS vs. obfuscated:** by default the channel is end-to-end encrypted
  (ECDH P-256 + AES-256-GCM). With `SHADOWSPRAY_NO_TLS=true` the browser cannot
  use WebCrypto, so payloads are only **obfuscated** (a keystream XOR) — that
  keeps them out of cleartext against passive inspection but is **not** encryption
  and does not stop an active man-in-the-middle. Prefer TLS; use `--no-tls` only
  behind a trusting network or a TLS-terminating proxy.
- **Exposing publicly:** keep `SHADOWSPRAY_BIND=127.0.0.1` unless you mean to
  expose the server; set `0.0.0.0` only when you understand the consequences.
- **Reverse proxy:** when a proxy terminates TLS in front of ShadowSpray, set
  `SHADOWSPRAY_TRUSTED_PROXY=<proxy-ip/cidr>` so client IPs are logged correctly.
