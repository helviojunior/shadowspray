# ShadowSpray with Docker Compose

Run [ShadowSpray](https://github.com/helviojunior/shadowspray) in a container.
`docker-compose.yml` runs the **pre-built image published to Docker Hub**
([`m4v3r1ckbr/shadowspray`](https://hub.docker.com/r/m4v3r1ckbr/shadowspray),
built and pushed by the Release workflow for each release). To **build from
source** instead (front-end + Go binary, see `Dockerfile`), use
`docker-compose.dev.yml`. Either way, the app is configured entirely through
`SHADOWSPRAY_*` environment variables (`shadowspray web --env`).

ShadowSpray drives its sprayer containers through a Docker daemon. This stack
runs them on the **host's own Docker daemon**, reached through the mounted
`/var/run/docker.sock`. (For an isolated nested daemon instead, see
[Running on a nested daemon](#running-on-a-nested-daemon-docker-in-docker).)

> **Security:** mounting `/var/run/docker.sock` gives the ShadowSpray container
> full control of the host Docker daemon — effectively root on the host. Only
> run it on a host you trust ShadowSpray on.

## Quick start

No clone needed — download the two files with `curl` and start. The published
image is pulled from Docker Hub:

```bash
mkdir shadowspray && cd shadowspray

# docker-compose.yml + .env (edit .env if you like; all values have defaults)
curl -fsSL -o docker-compose.yml https://raw.githubusercontent.com/helviojunior/shadowspray/main/examples/docker-compose/docker-compose.yml
curl -fsSL -o .env               https://raw.githubusercontent.com/helviojunior/shadowspray/main/examples/docker-compose/.env

docker compose up -d                 # pulls m4v3r1ckbr/shadowspray from Docker Hub
docker compose logs -f shadowspray   # grab the generated admin password (see below)
```

Already cloned the repo? Just `cd examples/docker-compose && docker compose up -d`
(the `.env` is already there).

To build the image from source instead of pulling it (needs the full repo):

```bash
docker compose -f docker-compose.dev.yml up -d --build
```

Then open **https://localhost:8443** (self-signed certificate → accept the
one-time browser warning). With `SHADOWSPRAY_NO_TLS=true` the URL is
**http://localhost:8443** instead.

After it is up, add a Docker host in the UI (type **local**, endpoint left
blank) — it resolves to the mounted host socket automatically, and sprays run
on the host daemon.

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

- **Image** — `docker-compose.yml` pulls `m4v3r1ckbr/shadowspray` from Docker
  Hub (tags: the release version and `latest`; multi-arch `amd64`/`arm64`),
  published by the Release workflow. `docker-compose.dev.yml` builds the same
  image locally from the `Dockerfile` below.
- **`Dockerfile`** (three stages, builds from source):
  - *frontend* (`node:22-alpine`) — `npm run build` compiles the React/Vite
    front-end into `dist`.
  - *builder* (`golang:1.26-alpine`) — seals the front-end into the obfuscated
    asset bundle (a per-build pepper) and compiles the single static Go binary,
    injecting the version and git hash via `-ldflags`.
  - *run* (`alpine:3.20`) — sets the container defaults (`SHADOWSPRAY_BIND=0.0.0.0`,
    `SHADOWSPRAY_PORT=8443`). Its entrypoint is the `shadowspray` binary with
    **no default sub-command**, so the image is a generic CLI: `docker run`
    passes its arguments straight to `shadowspray` (e.g. `… version`,
    `… add-user alice`, `… web --env`). The compose files set
    `command: ["web", "--env"]` to start the web server automatically.
- **Host Docker socket** — `/var/run/docker.sock` is bind-mounted in and the app
  points at it with `DOCKER_HOST=unix:///var/run/docker.sock`, so sprayer
  containers (and the sprayer image build) run on the **host daemon**. They show
  up in `docker ps` on the host alongside everything else.
- **Volumes:**
  - `shadowspray-data` → `/data` — app **state**: SQLite database, TLS
    certificate, sessions, users. Persisting this keeps your data and admin login
    across restarts.
  - `shadowspray-home` → `/root/.shadowspray` — the **downloaded-dependency
    cache** (sprayer image build context, external deps), reused across restarts.
  - `/var/run/docker.sock` — the **host Docker daemon** ShadowSpray controls.

## Common tasks

```bash
# Follow logs
docker compose logs -f shadowspray

# Stop / start
docker compose down
docker compose up -d

# Pull the newest published image and restart
docker compose pull && docker compose up -d

# Pin a specific published version (also selects the sprayer-deps release)
SHADOWSPRAY_VERSION=1.2.3 docker compose up -d

# Build from source instead of pulling (dev variant)
docker compose -f docker-compose.dev.yml up -d --build
```

## Running on a nested daemon (Docker-in-Docker)

If you would rather **not** expose the host Docker socket, run the sprayer
containers inside a nested, isolated daemon. Add a privileged `dind` service and
point ShadowSpray at it instead of the host socket:

```yaml
services:
  dind:
    image: docker:27-dind
    container_name: shadowspray-dind
    privileged: true            # required for Docker-in-Docker
    restart: unless-stopped
    environment:
      - DOCKER_TLS_CERTDIR=      # disable daemon TLS -> plain tcp on 2375
    command: ["--host=tcp://0.0.0.0:2375", "--host=unix:///var/run/docker.sock"]
    volumes:
      - dind-data:/var/lib/docker

  shadowspray:
    # ...same build/ports as above, but:
    depends_on: [dind]
    environment:
      - DOCKER_HOST=tcp://dind:2375   # instead of unix:///var/run/docker.sock
    volumes:
      # drop the /var/run/docker.sock mount; keep the data/home volumes
      - ${SHADOWSPRAY_DATA_MOUNT:-shadowspray-data}:/data
      - shadowspray-home:/root/.shadowspray

volumes:
  dind-data:
  shadowspray-data:
  shadowspray-home:
```

Every spray container then runs inside the nested daemon (and is **not** visible
in the host's `docker ps`); the host Docker socket is never exposed. The `dind`
service must run `privileged: true`.

## Notes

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
