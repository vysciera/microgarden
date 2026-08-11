# Microgarden

Microgarden is a small, single-owner application hosting control plane. It manages static web applications and OCI/Docker container applications, gives each application one or more public hostnames, and keeps the privileged Docker runtime boundary in the standalone Microflower Go host service.

Version 1.3.0 adds durable asynchronous Microflower jobs and application-data reset while retaining the first-class container-source ZIP path from 1.2.0. Long builds, pulls, deployments, restart, snapshot, restore, rollback and cleanup now return immediately as jobs with retained progress/output. The existing static ZIP, container ZIP and OCI-image release paths are unchanged.

See [`DEPLOYMENT.md`](DEPLOYMENT.md) for the clean-Pi installation sequence, validated production layout, recovery commands, and deployment edge cases.

## Architecture

```text
                         public internet
                               |
                         shared Caddy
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
           Microflower -----------------------+
        host-native service
                |
                +-- Docker socket
                +-- /srv/nvme/apps
                +-- Compose lifecycle
                +-- shared Caddy configuration
```

Microgarden is the control plane and operator UI. Microflower is a separate Go binary and systemd service installed directly on the Pi. Only Microflower can access Docker and host application storage. Microgarden reaches it through `/run/microflower/microflower.sock`.

A single shared Caddy stack owns ports 80/443 and the external `microgarden-proxy` network. Microgarden sends its management hostname to Microflower during reconciliation; hosted applications can use independent domains.

## Public management root

The exact management root `/` is intentionally not an administrative landing page. It renders the bundled image centered in the viewport with `yeah?` beneath it in Courier. The management UI favicon uses the bundled user-supplied artwork unchanged as its primary JPEG source, with derived ICO/PNG browser fallbacks.

Administrative routes remain path-based on the canonical management hostname:

```text
/login
/register
/dashboard
/applications
/applications/<id>
```

Microflower generates only explicit host routes. It does not create a wildcard route beneath the management hostname. Wildcard DNS can still point a family such as `*.neworigami.com` at the Pi; each hostname must then be assigned to an application so Microflower can render its explicit Caddy route. If wildcard TLS is intentionally introduced later, it requires an explicit DNS-01-capable Caddy configuration/provider.

## Runtime contract

Microgarden supports two runtime types.

### Static

Upload a ZIP containing a root `index.html`. Microgarden validates and extracts it into immutable release storage; Microflower launches the unprivileged `microflower-static` runtime image.

```text
release ZIP
  -> releases/<app-id>/<release>/site
  -> /site:ro in runtime
  -> :8080
```

Vue-style client routes fall back to `index.html`.

### Container

Container applications support two release sources.

**OCI image:** point the release at an existing image, for example:

```text
ghcr.io/your-account/project:v1.0.0
```

Prefer immutable image digests when available:

```text
ghcr.io/your-account/project@sha256:...
```

**Container ZIP:** upload a source archive containing a `Dockerfile` either at the ZIP root or inside one enclosing top-level project directory. Microgarden stores the ZIP beneath managed release storage and records its SHA-256. When the release is activated, Microflower verifies that digest, extracts the source into an ephemeral build directory, and runs the host Docker CLI to create a private local image such as:

```text
microgarden.local/<application-id>:<release-id>
```

No Git repository or container registry is required for this path. `.dockerignore` is honored by the normal Docker build command. Runtime environment variables and Microgarden secrets are not passed as Docker build arguments; they are injected only when the built container starts. Source ZIPs are limited to 256 MiB compressed, 1 GiB extracted, and 50,000 entries. The default build timeout is 15 minutes (`RUNTIME_BUILD_TIMEOUT`).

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

## Asynchronous runtime operations

Microgarden treats Microflower mutations as jobs rather than long request/response transactions. Application pages poll retained job state every few seconds and show status, stage, messages, build/pull output and captured failure logs. Active jobs may be cancelled from the same panel.

```text
Microgarden mutation
      -> 202 + job id
      -> Microflower worker
      -> durable job/events SQLite
      -> build/pull/start/probe/promote
      -> success / failure / cancellation
```

The job panel is independent of runtime status reads, so a long source build does not make the application page appear disconnected. Conflicting operations for the same application are rejected rather than racing. A failed or cancelled replacement retains the previous healthy runtime when one exists.

## Persistent application data

Every container application has a configurable persistent path. `/data` is the recommended convention for new Microgarden-native applications.

```text
host:
/srv/nvme/apps/microgarden/applications/<app-id>/data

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

### Resetting persistent data

Container application storage includes a destructive `reset data…` action. The operator chooses whether to create a recovery snapshot first and must type the application slug/name to confirm. Microflower stops the runtime when necessary, optionally snapshots the managed data directory, empties only that application data directory, recreates its mount root, restarts the prior runtime when it was running, and waits for health. Releases, domains, environment/secrets, deployment history and other applications are unaffected.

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
/srv/nvme/apps/microgarden/applications/<app-id>/snapshots/<snapshot-id>/
  data.tar.gz
  manifest.json
```

Snapshots include release/configuration metadata and reject unsafe archive paths or symlinks escaping the managed data root.

By default Microflower retains the latest five snapshots per application:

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

Release/data rollback does not recreate an old environment-variable configuration. Deployment history records configuration hashes so configuration-only replacements are visible, but v1.1 does not retain historical secret/configuration values for automatic configuration rollback.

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


On the application detail page, both `environment` and `deployments` are collapsible panels. They default open and can be folded away when focusing on runtime/storage/release controls.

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

Private `ghcr.io` pulls are authenticated by Microflower only.

Set:

```dotenv
GHCR_USERNAME=your-github-user
GHCR_TOKEN_FILE=/etc/microflower/ghcr_token
```

Write a read-only package token to the secret file:

```sh
printf '%s' "$CR_PAT" > /etc/microflower/ghcr_token
chmod 600 /etc/microflower/ghcr_token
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
- images that the Microflower itself pulled and that are no longer referenced by any release.

Microgarden does **not** blindly prune Docker volumes or unrelated images/networks. In particular, anonymous volumes created outside Microgarden's managed persistence model are not automatically deleted.

```dotenv
RUNTIME_CLEANUP_INTERVAL=1h
```

## Private Microflower boundary

The control-plane container has no Docker socket. Docker access belongs only to the host-native `microflower` service.

```text
Microgarden container (UID/GID 10001)
    |
    | /run/microflower/microflower.sock (root:10001, 0660)
    v
Microflower service (root)
    |
    +-- /var/run/docker.sock
    +-- /srv/nvme/apps
    `-- /run/microflower/caddy/admin.sock
```

The Microgarden Compose stack mounts the Microflower run directory read-only. Mounting the directory rather than a single socket file also means a Microflower restart can replace the socket inode without requiring the control-plane container to be recreated.

The Infrastructure UI is authenticated and CSRF-protected in Microgarden. Microflower itself does not expose a TCP listener.

## Data layout

Production uses the NVMe application root as the host authority:

```text
/srv/nvme/apps/
├── _system/
│   ├── caddy/
│   │   ├── compose.yaml
│   │   ├── Caddyfile
│   │   └── sites/
│   │       └── microgarden-managed.caddy
│   └── microgarden/
│       ├── compose.yaml
│       ├── .env
│       └── secrets/
├── microgarden/
│   ├── control/
│   │   ├── microgarden.sqlite
│   │   └── backups/
│   ├── releases/
│   └── applications/
│       └── <app-id>/
│           ├── data/
│           └── snapshots/
└── <operator Compose stacks>/
```

The control-plane container sees only its control/release directories and the Microflower socket. Microflower sees the host application tree. Hosted applications see only their own managed persistent mount.

Microgarden also binds its HTTP service to `127.0.0.1:${MICROGARDEN_HOST_PORT:-8080}` on the Pi. This is an emergency/local administration path rather than a public listener; if shared Caddy is broken, an SSH tunnel can still reach the control plane while you repair or restart `_caddy`.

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

The v1.1 control plane no longer starts an embedded host agent. For UI/backend-only development:

```sh
make init-local
make install
make dev
```

To exercise real runtime/infrastructure operations, run Microflower separately and make its Unix socket available to Docker Desktop. Set `MICROFLOWER_RUN_DIR` to the host directory containing `microflower.sock`, then:

```sh
make dev-runtime
```

`compose.dev.yaml` publishes only Microgarden on `127.0.0.1:8080`; shared Caddy and Microflower remain separate services.

## Production host initialization

For a fresh Pi, build Microflower as the normal login user, then bootstrap/install it as root:

```sh
cd microflower
make build
sudo ./ops/bootstrap-pi.sh
```

The root bootstrap deliberately does not compile Go code. It establishes `/srv/nvme/apps`, `microgarden-proxy`, the shared Caddy stack, the Microflower static runtime image, and `microflower.service`.

Then initialize Microgarden's durable state:

```sh
sudo ./ops/init-host.sh /srv/nvme/apps/microgarden
cp .env.example .env
chmod 600 .env
# edit .env and set APP_IMAGE, SITE_ADDRESS, BASE_URL, SESSION_SECRET and SETUP_TOKEN
sudo ./deploy.sh
```

`deploy.sh` copies the validated Microgarden Compose definition, `.env`, and secret-encryption key into `/srv/nvme/apps/_system/microgarden` before starting the control plane. That makes Microgarden itself visible to the Infrastructure UI as the protected `_microgarden` stack.


For a first-machine bootstrap where Microgarden is built directly on the Pi instead of pulled from a registry:

```dotenv
APP_IMAGE=microgarden:1.3.0-local
APP_PULL_POLICY=never
```

Build the image locally, then run `sudo ./deploy.sh`. Local mode verifies the image exists and recreates the disposable `microgarden` container so Docker Compose cannot retain a stale image ID after the local tag is rebuilt.

## Important environment settings

Microgarden owns control-plane configuration:

```dotenv
APP_IMAGE=ghcr.io/your-account/microgarden:1.3.0
SITE_ADDRESS=apps.survanity.com
BASE_URL=https://apps.survanity.com
MICROGARDEN_DATA_DIR=/srv/nvme/apps/microgarden
MICROGARDEN_STACK_DIR=/srv/nvme/apps/_system/microgarden
MICROFLOWER_SOCKET=/run/microflower/microflower.sock

SESSION_SECRET=...
SETUP_TOKEN=...
SESSION_DURATION=720h
ENV_KEY_FILE=./secrets/env_key
RUNTIME_RECONCILE_INTERVAL=20s
```

Runtime limits, registry credentials, Docker/Caddy paths and snapshot cleanup settings now belong to `/etc/microflower/microflower.env`, not Microgarden's `.env`.

## Development commands

```sh
make install        # install frontend dependencies
make test           # Go + dependency-free Vue source checks
make build          # production frontend + Microgarden server
make init-local     # initialize local Microgarden data only
make compose-up     # start the control plane against an existing Microflower socket
make dev-runtime    # Vite hot reload against that control plane
make compose-down
```

The Microgarden repository builds only the `microgarden` server. Microflower and its static/probe helpers are built in the separate Microflower repository.

## Scope of v1.2

Microgarden remains intentionally smaller than a general PaaS. v1.1 does not attempt to provide:

- Git/source builds;
- arbitrary buildpack detection;
- managed databases-as-services;
- multi-container application definitions;
- remote Microflower nodes;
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

The application view accepts drag-and-drop for `.env` imports, static ZIP releases, and container-source ZIP releases. This is particularly useful on macOS, where Finder/Open dialogs may hide or disable dotfiles such as `.env`. Drop the file directly onto the indicated target; clicking the same target still opens the normal file picker. `.env` imports are validated by Microgarden after reading the file and are limited to 256 KiB. Static release ZIPs retain the 64 MiB upload limit; container-source ZIPs use a 256 MiB upload limit and are rebuilt only by Microflower.
