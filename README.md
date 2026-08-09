# Microgarden

Microgarden is a small, single-owner application hosting control plane. It manages static web applications and OCI/Docker container applications, gives each application one or more public hostnames, and keeps the privileged Docker runtime boundary in a separate Go agent.

Version 1.0 is the reliability baseline: stateful deployments are snapshotted before replacement, candidates are health-gated, failed stateful candidates restore their pre-deploy data before the previous runtime is restarted, deployment history is retained, environment files can be imported/exported, application storage is visible, cleanup is conservative, and applications can be cloned without sharing persistent data.

## Architecture

```text
                         public internet
                               |
                              Caddy
                               |
                +--------------+---------------+
                |                              |
       apps.survanity.com              app.example.com
                |                              |
         Microgarden app               hosted runtime
        (no Docker socket)                    ^
                |                             |
                | Unix socket                 |
                v                             |
        microgarden-agent --------------------+
                |
                +-- Docker socket
                +-- application data/releases
                +-- Caddy admin Unix socket
```

The management hostname and hosted application hostnames are independent. A typical installation can use:

```text
apps.survanity.com       Microgarden management
project.neworigami.com   hosted application
other.example.net        another hosted application
```

Microgarden does not require hosted applications to live beneath its own hostname.

## Public management root

The exact management root `/` is intentionally not an administrative landing page. It renders the bundled image centered in the viewport with `yeah?` beneath it in Courier.

Administrative routes remain path-based on the canonical management hostname:

```text
/login
/register
/dashboard
/applications
/applications/<id>
```

A one-label wildcard beneath the management hostname redirects to the canonical root:

```text
anything.apps.survanity.com -> https://apps.survanity.com/
```

For arbitrary public HTTPS wildcard names, DNS must point `*.apps.survanity.com` at the server and the deployment must have a certificate strategy that covers the wildcard. Caddy routing support and public wildcard-certificate issuance are separate concerns; public wildcard ACME certificates normally require DNS challenge support.

## Runtime contract

Microgarden supports two runtime types.

### Static

Upload a ZIP containing a root `index.html`. The runtime agent extracts it into immutable release storage and launches the bundled `microgarden-static` server.

```text
release ZIP
  -> releases/<app-id>/<release>/site
  -> /site:ro in runtime
  -> :8080
```

Vue-style client routes fall back to `index.html`.

### Container

A container release points at an OCI image, for example:

```text
ghcr.io/your-account/project:v1.0.0
```

Prefer immutable digests when available:

```text
ghcr.io/your-account/project@sha256:...
```

Hosted containers are expected to listen on HTTP port `8080`. Microgarden does not publish per-application host ports; Caddy reaches the container over its application-specific Docker network.

Default runtime constraints are:

```text
read-only root filesystem
all Linux capabilities dropped
no-new-privileges
512 MiB memory
1 CPU
256 PIDs
64 MiB ephemeral /tmp
no Docker socket
no host network/PID/IPC namespace
```

## Persistent application data

Every container application has a configurable persistent path. `/data` is the recommended convention for new Microgarden-native applications.

```text
host:
/srv/microgarden/applications/<app-id>/data

container:
/data
```

Existing images that expect another path are supported. For example, if an image stores state in `/app/data`, set the application's persistent path to:

```text
/app/data
```

The host-side directory still remains application-ID-specific:

```text
applications/app_A/data -> container A /app/data
applications/app_B/data -> container B /app/data
```

Two instances of the same image can therefore both use `/app/data` without sharing data.

Microgarden inspects image-declared Docker `VOLUME` paths. If an image declares `/app/data` while Microgarden is configured for `/data`, deployment is refused rather than allowing Docker to silently create an unmanaged anonymous state volume. The configured Microgarden persistent path must cover every stateful image volume that would otherwise become anonymous.

## Health-gated deployments

Each application can define:

```text
health path       /healthz (or another HTTP path)
health timeout    30 seconds by default
```

The create-application UI starts with `/` as a convenient default, but applications migrated from v0.4.1 keep health gating disabled until you explicitly set a path. This avoids forcing a replacement or breaking an existing application whose root does not return a successful status. Leave the health path blank to disable application health gating.

Microgarden retries the health endpoint until the configured timeout expires. HTTP 2xx and 3xx responses are accepted.

### Static replacement

Static applications can keep the old runtime serving while the candidate starts and passes its health gate:

```text
old runtime serving
      |
create candidate
      |
health gate
      |
rename/switch stable runtime identity
      |
retire old runtime
```

### Stateful container replacement

Stateful containers use a stricter sequence because two containers must not write the same SQLite/data directory concurrently:

```text
stop old runtime
      |
pre-deploy snapshot
      |
start candidate against same managed data
      |
health gate
      |
activate candidate
      |
retire old container
```

This intentionally permits a short maintenance window during the health gate instead of running two writers against the same persistent data.

If a candidate starts, mutates persistent data, and then fails its health gate, Microgarden:

```text
stops/removes failed candidate
      |
restores pre-deploy snapshot
      |
restarts previous stateful runtime
```

The failed desired release/configuration is then paused rather than retried every reconciliation interval. Stop/start the application, or change its release/configuration, to explicitly retry it.

Snapshots only protect Microgarden-managed local persistent data. They cannot undo external side effects performed by a failed candidate against remote APIs/databases.

## Snapshots and rollback

Container data snapshots live at:

```text
/srv/microgarden/applications/<app-id>/snapshots/<snapshot-id>/
  data.tar.gz
  manifest.json
```

Snapshots include release/configuration metadata and reject unsafe archive paths or symlinks escaping the managed data root.

By default the agent retains the latest five snapshots per application:

```dotenv
RUNTIME_SNAPSHOT_RETENTION=5
```

The application view shows:

- container persistent path;
- Docker-host data path;
- current data size;
- retained snapshot count and size;
- snapshot timestamps/reasons;
- manual snapshot action;
- restore action while the application is stopped.

Deployment history can roll back a release. When the deployment has a pre-deploy snapshot, `release + data` also restores that snapshot before starting the previous release.

Release/data rollback does not recreate an old environment-variable configuration. Deployment history records configuration hashes so configuration-only replacements are visible, but v1.0 does not retain historical secret/configuration values for automatic configuration rollback.

## Deployment history

Microgarden stores runtime events in SQLite. Records include, when relevant:

```text
action/result
release ID
previous release ID
configuration hash
previous configuration hash
pre-deploy snapshot ID
container ID
message
timestamp
```

This covers deployments, replacements, start/stop/restart, snapshots, restores, rollbacks, and clones.

## Application environment and secrets

Container configuration is application-scoped and survives release changes.

Three kinds are supported:

```text
variable
  APP_ENV=production

secret env
  SESSION_SECRET=••••••••

secret file
  API_TOKEN -> /run/microgarden-secrets/api_token
  API_TOKEN_FILE=/run/microgarden-secrets/api_token
```

Ordinary variables are stored as plain SQLite values. Secret values are AES-GCM encrypted before entering SQLite and are never returned to the frontend after save.

The encryption key is a separate operator secret:

```text
./secrets/env_key                 local project
/etc/... or deployment directory production
```

Compose mounts it only into the control plane. It is intentionally not included in application data or hosted containers.

Changing environment/secrets changes the application's configuration hash and causes a replacement deployment. Persistent application data continues to use the same managed host directory.

`MICROGARDEN_*` environment names are reserved. Microgarden injects runtime identity values such as application/release/domain metadata itself.

## `.env` import and export

The Application view can import an ordinary `.env` file. Import supports:

```text
NAME=value
export NAME=value
NAME="quoted value"
NAME='literal value'
```

Imports are literal. Microgarden does not run a shell, evaluate commands, or expand `${OTHER_VARIABLE}` references.

Names that look like secrets (`*_SECRET`, `*_PASSWORD`, `*_TOKEN`, `*_API_KEY`, etc.) default to encrypted secret entries unless an existing configuration entry already establishes its kind.

Export produces a normal `.env` containing ordinary variables. Secret values are never exported; they appear only as comments/placeholders.

Microgarden does not write nested `.env` files into hosted images. Applications should consume process environment variables (or `*_FILE` values for secret files). This avoids ambiguous precedence between baked image files, nested development `.env` files, Dockerfile `ENV`, and runtime configuration.

## Private GHCR images

Private `ghcr.io` pulls are authenticated by the runtime agent only.

Set:

```dotenv
GHCR_USERNAME=your-github-user
GHCR_TOKEN_FILE=./secrets/ghcr_token
```

Write a read-only package token to the secret file:

```sh
printf '%s' "$CR_PAT" > ./secrets/ghcr_token
chmod 600 ./secrets/ghcr_token
```

The release still stores only the image reference/digest. The GHCR token is not stored in Microgarden SQLite, Docker labels, hosted application environments, or release metadata.

## Cloning applications

`clone application` creates a new application identity with:

- a new application ID;
- a new slug/domain supplied by the owner;
- the same runtime type, persistence path, health policy, description, and visibility;
- optionally copied application configuration/secrets;
- optionally copied active release.

Persistent data is never shared or copied automatically. The clone starts with its own empty:

```text
applications/<new-app-id>/data
```

This is safe for running multiple independent instances of the same image.

## Runtime cleanup

Cleanup runs periodically and can also be triggered from the Applications index.

It is deliberately conservative. Microgarden removes only resources it can positively identify as its own:

- stale Microgarden candidate/previous/probe containers;
- managed application containers/networks for applications no longer present;
- old snapshots beyond retention;
- images that the Microgarden agent itself pulled and that are no longer referenced by any release.

Microgarden does **not** blindly prune Docker volumes or unrelated images/networks. In particular, anonymous volumes created outside Microgarden's managed persistence model are not automatically deleted.

```dotenv
RUNTIME_CLEANUP_INTERVAL=1h
```

## Private runtime-agent boundary

The control plane has no Docker socket. Only `microgarden-agent` mounts:

```text
/var/run/docker.sock
```

Control-plane -> agent communication uses:

```text
/run/microgarden/agent.sock
```

The socket is `root:10001` mode `0660`; the agent retains only the `CHOWN` capability required to establish that ownership while all other Linux capabilities are dropped.

Caddy administration also uses a private Unix socket shared only by Caddy and the agent.

## Data layout

Production defaults to:

```text
/srv/microgarden/
├── control/
│   ├── microgarden.sqlite
│   └── backups/
├── releases/
│   └── <app-id>/...
├── applications/
│   └── <app-id>/
│       ├── data/
│       └── snapshots/
└── agent/
    └── images/
```

The control-plane container sees `control/` and `releases/`. The agent sees the full Microgarden data root. Hosted applications see only their own configured persistent mount.

## Backups

There are two layers:

1. SQLite/control snapshots handled by Microgarden's existing backup commands.
2. Restic/off-site backup of the entire Microgarden data root through `ops/backup.sh`.

The full-data Restic path covers control data, application persistent data, releases, and retained snapshots. The application-secret encryption key is deliberately separate; back it up independently and securely if you need encrypted application secrets to be recoverable from a restored database.

Configure optional Restic settings in `.env`:

```dotenv
RESTIC_REPOSITORY=
RESTIC_PASSWORD=
```

Then:

```sh
./ops/backup.sh
```

## Local Docker Desktop setup

Do not use `init-host.sh` on macOS. Use the Docker Desktop initializer:

```sh
cp .env.example .env
./ops/init-local.sh
```

It defaults to:

```text
<repo>/.microgarden-local
```

and prints the absolute value to place in:

```dotenv
MICROGARDEN_DATA_DIR=/Users/.../microgarden/.microgarden-local
```

Recommended local settings:

```dotenv
APP_IMAGE=microgarden:dev
SITE_ADDRESS=apps.localhost
BASE_URL=https://apps.localhost
RUNTIME_RECONCILE_INTERVAL=5s
```

Start the complete Dockerized stack:

```sh
make compose-up
```

Use:

```text
https://apps.localhost
```

For frontend hot reload while preserving the real Dockerized backend/agent boundary:

```sh
make dev-runtime
```

This runs Vite against the Dockerized control plane at `127.0.0.1:8080`; do not run the host-native backend when testing runtime-agent behavior on macOS.

## Production host initialization

On the Linux host/Pi:

```sh
sudo ./ops/init-host.sh /srv/microgarden
```

This establishes stricter production ownership:

```text
control/releases     UID/GID 10001
applications root    root-owned
secret files         root:root 0600
```

Then configure `.env`, DNS, Caddy TLS/wildcard behavior as appropriate, and start:

```sh
docker compose up -d
```

## Important environment settings

```dotenv
APP_IMAGE=ghcr.io/your-account/microgarden:1.0.0
SITE_ADDRESS=apps.survanity.com
BASE_URL=https://apps.survanity.com
MICROGARDEN_DATA_DIR=/srv/microgarden

SESSION_SECRET=...
SETUP_TOKEN=...
SESSION_DURATION=720h

ENV_KEY_FILE=./secrets/env_key
GHCR_USERNAME=
GHCR_TOKEN_FILE=./secrets/ghcr_token

RUNTIME_RECONCILE_INTERVAL=20s
RUNTIME_MEMORY_BYTES=536870912
RUNTIME_NANO_CPUS=1000000000
RUNTIME_PIDS_LIMIT=256
RUNTIME_SNAPSHOT_RETENTION=5
RUNTIME_CLEANUP_INTERVAL=1h
```

## Development commands

```sh
make install        # install frontend dependencies
make test           # Go tests/vet + lockfile consistency + dependency-free Vue source checks
make build          # production Vue build + all Go binaries
make init-local     # Docker Desktop data-root setup
make compose-up     # build/start local full runtime stack
make dev-runtime    # Vite hot reload + Dockerized control plane/agent
make compose-down
```

The backend Makefile builds:

```text
microgarden
microgarden-agent
microgarden-static
microgarden-probe
```

## Scope of v1.0

Microgarden remains intentionally smaller than a general PaaS. v1.0 does not attempt to provide:

- Git/source builds;
- arbitrary buildpack detection;
- managed databases-as-services;
- multi-container application definitions;
- remote runtime agents;
- autoscaling;
- Kubernetes-style scheduling/orchestration;
- automatic migration-aware database rollback.

The core contract remains:

```text
application
  -> release
  -> configuration
  -> managed persistent data
  -> health-gated runtime
  -> domain
```

That narrow contract is deliberate.


### Frontend lockfile rule

The Dockerfile Node/npm version is authoritative. `npm run check` validates the direct `package.json` declarations against `package-lock.json` without registry access. When frontend dependencies change, regenerate the lockfile using the same Node/npm image used by the Dockerfile before committing or building.

## Frontend dependency lock

The Docker frontend builder is authoritative for Node/npm: Node `24.16.0` with npm `11.13.0`. If `frontend/package.json` changes, regenerate the lockfile with the same toolchain:

```sh
make frontend-lock
```

`make test` performs an offline direct-dependency consistency check before the Vue source checks, while CI pins the same npm release before `npm ci`.

### Drag-and-drop uploads

The application view accepts drag-and-drop for `.env` imports and static ZIP releases. This is particularly useful on macOS, where Finder/Open dialogs may hide or disable dotfiles such as `.env`. Drop the file directly onto the indicated target; clicking the same target still opens the normal file picker. `.env` imports are validated by Microgarden after reading the file and are limited to 256 KiB. Static release ZIPs retain the 64 MiB upload limit.
