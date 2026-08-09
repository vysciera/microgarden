# microgarden

microgarden is a small, single-owner application hosting control plane derived from Flowerpress. The management interface is intended to live at a private administrative origin such as `apps.survanity.com`, while hosted applications use independent public hostnames such as `garden.neworigami.com`, `void.neworigami.com`, or another domain entirely.

Version 0.4.1 keeps the constrained runtime-agent model, private GHCR pulls, encrypted application configuration/secrets, management-domain wildcard handling, and the image-only public root. This storage-focused patch adds configurable persistent container paths and prevents image-declared Docker volumes from silently becoming unmanaged anonymous state volumes. The control plane remains available at `/login`, `/register`, `/dashboard`, and `/applications`.

## Architecture

```text
Internet
   |
 Caddy ------------------------------------------------------+
   |                                                         |
   | management                                              | application routes
   v                                                         v
apps.survanity.com                                    garden.neworigami.com
   |                                                         |
microgarden control plane                                    |
   |                                                         |
   | /run/microgarden/agent.sock                             |
   v                                                         |
runtime agent ---- /var/run/docker.sock ---- Docker          |
   |                                      |                  |
   |                                      +-- garden container
   |                                      |      :8080
   |                                      +-- void container
   |                                             :8080
   |
   +---- /run/caddy-admin/admin.sock ---- Caddy admin API
```

The control-plane process never receives the Docker socket or Caddy administration socket. Only the runtime-agent service receives those capabilities.

The runtime agent itself has `network_mode: none`; its privileged integrations are local Unix sockets and the shared runtime data root.

## Data ownership

```text
/srv/microgarden/
├── control/                  # mounted into control plane
│   ├── microgarden.sqlite
│   └── backups/
├── releases/                 # mounted into control plane + agent
│   └── app_.../
│       └── static-.../site/
└── applications/             # agent only
    └── app_.../
        └── data/             # mounted at the application's configured persistent path
```

The control plane can write its SQLite database and immutable release artifacts, but it is not given filesystem access to hosted application data.

The agent distinguishes the path it sees inside its own container (`DATA_ROOT`) from the equivalent path Docker Engine must use as a bind-mount source (`DOCKER_DATA_ROOT`). On the production Linux host both normally resolve to `/srv/microgarden`; on Docker Desktop the former remains `/srv/microgarden` while the latter is the absolute macOS `.microgarden-local` path.

## Application model

```text
application app_...
├── name / slug / description
├── runtime: static | container
├── visibility: public | unlisted | private
├── desired state: stopped | running
├── domains
│   ├── garden.neworigami.com [primary]
│   └── flowers.neworigami.com [alias]
└── releases
    ├── v0.1.0
    └── v0.4.0 [active]
```

Desired state belongs to SQLite. Observed state belongs to the runtime agent. The UI reports both independently.

## Reconciliation

The control plane sends the complete application specification to the agent after meaningful mutations and every 20 seconds by default.

For a desired-running application, the agent:

1. validates the application specification;
2. creates or verifies its dedicated Docker bridge network;
3. connects Caddy to that network;
4. resolves the active release;
5. pulls the required image when a runtime must be created;
6. replaces a stale container when the active release changes;
7. creates the constrained container;
8. starts it;
9. observes container state;
10. atomically loads the generated Caddyfile through Caddy's Unix admin socket.

Reconciliation is idempotent. Sending the same specification repeatedly should not recreate an already-correct runtime.

Applications deleted from microgarden are pruned from Docker on the next reconciliation: their runtime container and application network are removed. Persistent application data is deliberately retained on disk so deleting metadata is not an implicit data-destruction operation.

## Runtime isolation

Every hosted application receives its own bridge network:

```text
Caddy
├── mgnet-<garden-id> ---- garden container
├── mgnet-<void-id> ------ void container
└── mgnet-<other-id> ----- other container
```

Hosted applications therefore do not automatically share a Docker network with each other.

Hosted containers are created with these default constraints:

- no published host ports;
- HTTP expected on container port `8080`;
- read-only root filesystem;
- `/tmp` as a limited tmpfs;
- all Linux capabilities dropped;
- `no-new-privileges`;
- no host network/PID/IPC namespace;
- no Docker socket;
- no arbitrary host mounts;
- default 512 MiB memory limit;
- default 1 CPU;
- default 256 PID limit;
- restart behavior controlled by reconciliation rather than Docker restart policy.

The defaults can be changed globally with environment variables, but v0.3 intentionally does not expose arbitrary per-application Docker flags.

## Static applications

Static releases are uploaded as ZIP archives from the application detail page.

The contract is:

```text
release.zip
├── index.html
└── assets/
    ├── app.js
    └── app.css
```

`index.html` must be at the ZIP root. Upload handling rejects path traversal and symlink entries and enforces limits of 64 MiB compressed, 256 MiB extracted, and 10,000 archive entries.

The extracted release directory is immutable from the runtime's perspective and is bind-mounted read-only as `/site`. Static releases run through the bundled `microgarden-static` Go server on `:8080`; it serves real files directly and falls back to the release root `index.html` for client-side SPA routes. The agent reuses its own already-pulled microgarden image for this runtime rather than depending on a separate static-server image.

Static release deletion removes that release's extracted files. Deleting an application removes all of its static release files while retaining `applications/<id>/data` if any exists.

## Container applications

A container release contains an OCI/Docker image reference and may also specify an immutable SHA-256 digest.

Example:

```text
ghcr.io/vysciera/garden:v0.4.2
sha256:...
```

The hosted-image contract for v0.3 is deliberately narrow:

- listen for HTTP on `:8080`;
- use the configured persistent path for writable state (`/data` by default);
- tolerate a read-only root filesystem;
- use `/tmp` for ephemeral temporary files.

The agent mounts only that application's managed persistent directory at the configured container path.

### Private GHCR images

microgarden v0.3 can pull private `ghcr.io` releases without relying on a prior host-level `docker login`. Registry credentials belong only to the runtime agent. GitHub Packages currently requires a personal access token (classic) for this external authentication path; `read:packages` is sufficient for image downloads.

Set the GitHub account name in `.env`:

```dotenv
GHCR_USERNAME=your-github-user
GHCR_TOKEN_FILE=./secrets/ghcr_token
```

Then write a GitHub Packages token with read access to the agent-only secret file:

```bash
printf '%s' "$CR_PAT" > ./secrets/ghcr_token
chmod 600 ./secrets/ghcr_token
```

`ops/init-local.sh` and `ops/init-host.sh` create an empty credential file with appropriate local/production permissions. Leaving `GHCR_USERNAME` unset disables GHCR authentication and continues to allow public images.

The token is mounted into the agent at `/run/secrets/ghcr_token`. It is not present in the control-plane container, hosted application containers, release records, Docker labels, or generated routing configuration. The agent reads the credential only when it is about to pull an image under `ghcr.io/` and sends Docker Engine the standard `X-Registry-Auth` payload.

Container releases continue to contain only the image reference/digest, for example:

```text
ghcr.io/vysciera/private-project:v0.4.0
sha256:...
```

Credential rotation therefore does not require modifying existing release records; replace the secret file and recreate/restart the agent.

This agent credential applies to hosted application releases. If microgarden's own `APP_IMAGE` is private, Docker Compose must still be able to pull that image before the agent starts (for example through host/CI registry authentication).

## Public management-domain root

The management hostname intentionally has no public landing interface. A request to the exact root:

```text
https://apps.survanity.com/
```

renders the bundled `him.png` centered in the viewport with `yeah?` beneath it in Courier. The administrative SPA remains available directly at:

```text
/login
/register
/dashboard
/applications
```

The authenticated microgarden header links to `/dashboard`, so the public `/` route is never needed for control-plane navigation.

## Caddy routing

microgarden's management hostname is independent from hosted domains. An application may therefore be managed at:

```text
apps.survanity.com
```

while running at:

```text
garden.neworigami.com
```

The agent is the source of truth for microgarden-managed Caddy routes. It generates the complete active routing configuration and loads it through:

```text
/run/caddy-admin/admin.sock
```

The Caddy admin socket is mounted only by Caddy and the runtime agent. It is not exposed over TCP.

Public and unlisted applications route to their running container. Private applications retain their hostname configuration but return `404`. Applications that are not currently runnable return `503` rather than being silently routed to a stale container.

microgarden prevents an application from claiming the management hostname or any hostname beneath it. A wildcard management route also canonicalizes one-label subdomains back to the public root:

```text
anything.apps.survanity.com -> https://apps.survanity.com/
```

For a public deployment, DNS must point the wildcard hostname at the microgarden ingress. HTTPS wildcard routing also requires a certificate covering `*.SITE_ADDRESS`; public ACME wildcard issuance requires DNS-challenge support (or an externally provisioned wildcard certificate). Docker Desktop/local Caddy can use its local CA for local testing.

## Application configuration and secrets

Container applications have application-scoped runtime configuration. Configuration survives release changes and code rollback. Changing configuration while an application is running causes the agent to replace the container with the same active release and persistent storage mount.

Two kinds are supported:

- `variable`: stored as ordinary SQLite text and returned to the owner UI;
- `secret`: encrypted before it is stored, injected as a container environment variable, and never returned to the browser after save;
- `secret_file`: encrypted before storage, installed into the stopped container at `/run/microgarden-secrets/<lowercase-name>`, and exposed to the application through `<NAME>_FILE`.

Configuration names must match `[A-Za-z_][A-Za-z0-9_]*`. The `MICROGARDEN_*` namespace is reserved. microgarden injects runtime metadata automatically:

```text
MICROGARDEN_APP_ID
MICROGARDEN_RELEASE_ID
MICROGARDEN_RELEASE_VERSION
MICROGARDEN_PRIMARY_DOMAIN
```

The master encryption key is an operator secret at `./secrets/env_key` locally (mounted as `/run/secrets/env_key` in the control plane). `ops/init-local.sh` and `ops/init-host.sh` generate it when absent. It is deliberately excluded from Git and should be stored separately from microgarden backups. A database backup without this key cannot decrypt hosted-application secret values.

Secret plaintext is resolved only by the control plane during reconciliation and sent to the local runtime agent over the private Unix socket. Secret environment values are supplied to Docker as hosted-container environment values. Secret-file values are copied into the newly-created stopped container before it starts, so they do not appear in Docker inspect environment output. Secret values are never written to release records, Docker labels, Caddy configuration, or audit/log output by microgarden.

## Runtime observations

The application detail page exposes:

- desired state;
- observed Docker state;
- Docker health state when the image defines a healthcheck;
- active runtime release;
- container ID;
- image reference;
- uptime;
- memory usage;
- CPU usage;
- restart count reported by Docker;
- on-demand recent stdout/stderr logs;
- explicit restart action.

Logs are read directly from Docker on demand and are not copied into SQLite.

## Local development

Requirements: Go with CGO support, a C compiler, SQLite development headers, Node.js 22/24, and npm.

The control plane can still be developed without running the agent:

```bash
cp backend/.env.example backend/.env
npm --prefix frontend install --no-audit --no-fund
make dev
```

Then open `http://localhost:5173/register` and use the `SETUP_TOKEN` from `backend/.env`.

When testing live runtime behavior, do not pair Vite with the native macOS Go backend: that process cannot see the agent's Docker-only Unix socket. Use the Dockerized control plane instead:

```bash
make dev-runtime
```

The development Compose override publishes the Dockerized control plane only on `127.0.0.1:8080`, then Vite proxies `/api/*` there while the control plane talks to the real agent socket. This preserves frontend hot reload without accidentally querying a second, host-native microgarden backend.

Validation:

```bash
make test
make build
```

`make test` performs Go formatting/tests/vet plus dependency-free Vue/JavaScript source checks. `make build` produces `backend/bin/microgarden`, `backend/bin/microgarden-agent`, and the bundled `backend/bin/microgarden-static` runtime after embedding the Vite production build.

The runtime agent is normally exercised through Docker Compose because it needs Docker and Caddy Unix sockets.

### Docker Desktop runtime test

On macOS/Docker Desktop, initialize a development-only bind-mount tree without production UID/GID ownership changes:

```bash
./ops/init-local.sh
```

By default this creates `.microgarden-local/` in the repository and prints the exact `MICROGARDEN_DATA_DIR` value to copy into `.env`. You can choose another absolute development path:

```bash
./ops/init-local.sh /Users/you/Developer/microgarden-data
```

The local initializer uses permissive directory modes inside that dedicated development tree so the UID `10001` control-plane container and root-run runtime agent can both write through Docker Desktop bind mounts. Do not use it for production; `ops/init-host.sh` remains the production/NVMe initializer.

A typical local `.env` uses:

```dotenv
APP_IMAGE=microgarden:dev
SITE_ADDRESS=apps.localhost
BASE_URL=https://apps.localhost
MICROGARDEN_DATA_DIR=/absolute/path/printed/by/init-local.sh
RUNTIME_RECONCILE_INTERVAL=5s
```

For a private GHCR test, additionally set:

```dotenv
GHCR_USERNAME=your-github-user
GHCR_TOKEN_FILE=./secrets/ghcr_token
```

and place the read-only Packages token in `./secrets/ghcr_token` before starting Compose.

Then start the full local runtime with:

```bash
make compose-up
```

## Production host initialization

Copy and configure the environment first:

```bash
cp .env.example .env
openssl rand -base64 48   # SESSION_SECRET
openssl rand -base64 32   # SETUP_TOKEN
chmod 600 .env
```

For the proposed topology:

```dotenv
SITE_ADDRESS=apps.survanity.com
BASE_URL=https://apps.survanity.com
MICROGARDEN_DATA_DIR=/srv/microgarden
```

Initialize the persistent host/NVMe directories once:

```bash
sudo ./ops/init-host.sh /srv/microgarden
```

This creates the control/release directories as UID/GID `10001:10001` for the unprivileged microgarden process and leaves the hosted-application data root agent-owned.

Then deploy:

```bash
./deploy.sh
```

The deployment preflight checks the data-root layout and Docker socket, snapshots the database before upgrades, validates the bootstrap Caddy configuration, starts the control plane, Caddy, and agent, checks the agent Unix socket, and performs the public HTTPS health test.

## DNS

Application domains are explicit records in microgarden. DNS must point those hostnames at the machine running Caddy. microgarden does not alter DNS itself.

For example:

```text
apps.survanity.com       -> microgarden host
neworigami.com           -> NewOrigami host
 garden.neworigami.com   -> microgarden/Caddy host
 void.neworigami.com     -> microgarden/Caddy host
```

Those may all be the same physical machine if desired.

## Backups

A local control-plane snapshot contains SQLite plus a SHA-256 manifest:

```bash
docker compose exec -T app microgarden backup /srv/microgarden/control/backups
```

Verify one with:

```bash
docker compose exec -T app microgarden verify-backup /srv/microgarden/control/backups/microgarden-...
```

`./ops/backup.sh` first creates that verified SQLite snapshot. If Restic is configured, it then backs up the entire `/srv/microgarden` tree, including releases and hosted application persistent data.

Code rollback and data rollback remain intentionally separate. Reverting a container release does not reverse schema/data migrations performed by that hosted application.

## NewOrigami integration

NewOrigami should continue to reference microgarden applications by stable ID and cache enough public metadata to render without a live dependency:

```text
hosted_application_id  = app_...
hosted_application_url = https://garden.neworigami.com
```

NewOrigami should not read microgarden's SQLite database directly. A narrow machine-to-machine synchronization API can be added later.

## Machine endpoints

```text
GET /api/healthz
GET /api/readyz
```

Authenticated runtime endpoints include:

```text
GET  /api/runtime-agent
GET  /api/applications/{id}/runtime
POST /api/applications/{id}/restart
GET  /api/applications/{id}/logs?tail=300
```

`/api/readyz` keeps management readiness independent from the agent: it reports the runtime-agent state but does not make the control plane unavailable merely because the runtime agent is temporarily disconnected.

## Deliberately deferred

v0.3 does not implement:

- source/Git builds;
- registry credentials other than the agent-scoped GHCR credential;
- browser-based secret entry/storage;
- arbitrary environment variables or secrets;
- per-application resource-limit editing;
- multi-container applications;
- managed databases;
- remote runtime agents;
- rolling/zero-downtime deployments;
- persistent centralized logging;
- automatic data rollback.

Those can be added without changing the core `desired state -> constrained agent -> observed state` model.


## Persistent container storage (v0.4.1)

Container applications have a `persistent_path` setting. `/data` remains the default, but existing images may use paths such as `/app/data` or `/var/lib/project`.

microgarden always keeps the host-side storage at:

```text
/srv/microgarden/applications/<application-id>/data
```

(or the Docker Desktop equivalent under `.microgarden-local`) and binds that same directory to the application's configured container path on every replacement.

Before creating a container, the runtime agent inspects the image's declared Docker `VOLUME` entries:

- no declared volumes: the configured microgarden path is used normally;
- exactly one declared volume matching `persistent_path`: the microgarden bind overrides the image volume and remains durable;
- declared volumes that do not match `persistent_path`: startup is refused with an actionable warning;
- additional declared volumes beyond the managed path: startup is refused rather than allowing Docker to create unmanaged anonymous state volumes.

microgarden v0.4.1 intentionally manages one persistent data path per application.


### Upgrading a v0.4 container that already used an anonymous image volume

v0.4 always mounted microgarden storage at `/data`. If an image declared another volume such as `/app/data`, Docker may already have created an anonymous volume there. v0.4.1 detects this mismatch and, when the old container still exists, leaves it running rather than replacing it immediately.

Before changing `persistent_path` to the image volume, copy the old state into microgarden's managed application directory. For a running legacy container where `/data` is the existing microgarden bind, a common one-time migration is:

```sh
docker exec <container> sh -lc 'cp -a /app/data/. /data/'
```

Verify the copied data before saving `persistent_path=/app/data`. The next reconciliation will bind the same microgarden-managed host directory at `/app/data` and replacements will thereafter retain the data. microgarden does not automatically merge anonymous-volume contents because doing so could overwrite existing managed state.
