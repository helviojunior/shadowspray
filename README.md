# ShadowSpray — Password Spray Orchestrator (`shadowspray`)

A stand-alone orchestrator for **authorized** password-spraying engagements, in a
single Go binary. It drives spray/enumeration jobs across a pool of Docker hosts,
with an encrypted web UI embedded in the binary and served from memory.

> ShadowSpray is a fork of the NullOps web framework, reusing its encrypted
> channel and auth, with the spray engine ported from `o365spray` and the
> worker/queue model and UI from `shadowindex`. See [TODO.md](TODO.md).

```bash
shadowspray web -b 0.0.0.0 -p 8443
```

> ⚠️ **Authorized testing only.** ShadowSpray is a red-team/pentest tool. Use it
> exclusively against systems you are explicitly authorized to test. Every
> outbound request is recorded in the audit trail.

## Highlights

- **Single binary**, encrypted front-end served from memory; `/api` sealed with
  ECDH P-256 → HKDF-SHA256 → AES-256-GCM (one key per session).
- **One SQLite database** holds everything: auth/sessions, campaign control,
  jobs, results, audit trail, console output, hosts, pools, webhooks, settings.
- **Docker spray engine** (pluggable; TrevorSpray first): runs each job in an
  ephemeral container with **no bind-mount** — inputs/results stream over the
  Docker API. Tor-in-container by default for source-IP rotation.
- **Pool of Docker hosts**: local socket or remote tcp/mTLS, jobs distributed
  across them with per-host concurrency.
- **Native orchestrator** (replaces the Jenkins pipeline): worker pool, retries,
  lockout detection, heartbeat + watchdog re-queue of orphaned jobs.
- **HTTP audit trail**: a Python `requests`/`httpx` shim inside each container
  logs every outbound call into a per-instance SQLite, merged back idempotently;
  each row carries the Docker instance id.
- **Anti-lockout gate**: cap distinct passwords per user within a time window
  (e.g. 3 / 24h).
- **Webhooks** on credential found: chip recipients, JSON/form/custom body with
  `{username}`/`{password}`/… variables, custom headers with per-header *secret*
  flag, and test send.
- **Live console** (Jenkins-style): per-job and global tail over the encrypted
  channel.

## Build

The front-end is built first, sealed into an obfuscated blob, then embedded by
Go. The Makefile drives both.

```bash
make            # front-end (Docker or local npm) + assetpack + go build -> ./build
make local      # host build for the current platform
make all        # cross-compile (Windows/Linux/macOS; amd64/386/arm64)
FRONTEND_BUILDER=local make   # use the host's npm instead of Docker
```

External runtime dependencies (the sprayer container's Dockerfile + Python
scripts) are **not** bloating the binary: they are downloaded from the matching
GitHub release (`.../tags/v<version>.zip`, falling back to `main`) and cached in
`~/.shadowspray/cache`, with an embedded copy as the offline fallback.

## Run

```bash
shadowspray create-tls                 # self-signed cert (auto on first run too)
shadowspray add-user -u admin          # first run creates 'admin' with a random pass
shadowspray web -b 0.0.0.0 -p 8443
```

By default all state lives in the **current directory** (the execution
location). Use `--home` to store it under `~/.shadowspray`, or `--data-dir
<path>` for an explicit location.

Subcommands: `web`, `create-tls`, `add-user` / `users` / `sessions` / `mfa-qr`,
`version`.

## How it works

1. **Campaign** — pick a mode (spray, user-enum, tenant-recon), a domain, a
   profile (`full` = Tor, `python-direto` = no Tor) and a pool. The preparer
   normalizes users to e-mails, dedups against the database (found credentials,
   non-existent users, already-tried combos, the anti-lockout gate) and splits
   the work into randomized spray files.
2. **Jobs** — each spray file is a job. The orchestrator claims pending jobs and
   runs `pool.Simultaneous` containers per enabled host.
3. **Container** — a TrevorSpray image (built on each host from the downloaded
   context). The spray file is streamed in; Tor bootstraps (full profile); the
   public IP is fetched via an audited Python script; results and the audit DB
   are streamed back out.
4. **Results** — valid logins, tried logins (attempt tracking: user, password,
   time, status, external IP) and O365 tenant info are parsed and stored;
   webhooks fire on each found credential.

## Architecture (Go packages)

| Package | Role |
|---|---|
| `pkg/spraydb` | SQLite model & store (campaigns, jobs, results, audit, hosts, pools, webhooks, settings) |
| `pkg/prepare` | target preparation (o365spray `prepara.py` port) |
| `pkg/sprayer` | pluggable sprayer interface + TrevorSpray plugin (plan/parse) |
| `pkg/dockerx` | Docker SDK runner (no bind-mount), image build/ensure |
| `pkg/orchestrator` | worker pool, retries, watchdog, result persistence, audit merge |
| `pkg/hostmgr` | host health + image ensure |
| `pkg/depsfetch` | GitHub-release download/cache of the container context |
| `pkg/webhook` | credential-found webhook engine |
| `pkg/sprayapi` | encrypted-channel action dispatcher |
| `pkg/server` | domain-agnostic HTTPS server (handshake/login/session + dispatcher) |
| `pkg/{crypto,auth,session,tlsutil,assets}` | reused NullOps infrastructure |

## License

See [LICENSE](LICENSE).
