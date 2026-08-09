# Changelog

## 1.0.0

- Added application health-check path/timeout configuration.
- Added retrying candidate health probes and health-gated runtime activation.
- Added pre-deploy snapshots for stateful container deployments.
- Failed stateful candidates now restore their pre-deploy local data snapshot before the previous runtime is restarted.
- Added failed-candidate pause behavior to prevent destructive reconciliation retry loops; stop/start or change release/configuration to retry.
- Added manual snapshots, snapshot restore, size reporting, host-storage visibility, and configurable snapshot retention.
- Added deployment history with release/configuration transitions, snapshot IDs, container IDs, outcomes, and rollback actions.
- Added release-only and release-plus-data rollback.
- Added literal `.env` import and secret-safe `.env` export.
- Added application cloning with optional configuration/release copy and guaranteed independent persistent data.
- Added conservative periodic/manual runtime cleanup for Microgarden-owned containers, networks, old snapshots, and agent-pulled unreferenced images.
- Retained v0.4.1 configurable persistent mount paths and strict image-declared-volume collision checks.
- Retained encrypted application variables/secrets/secret files, private GHCR authentication, management wildcard redirect behavior, and the image-only public root.

## v1.0 file-drop update

- Added reusable drag-and-drop file selection to application management without changing the v1.0 version.
- Hidden `.env` files can be dropped directly from Finder onto the environment import target; the fallback picker no longer filters by MIME/extension, so macOS dotfile metadata cannot make a valid `.env` unselectable.
- Static ZIP release uploads use the same drop target and retain the normal file picker fallback.
- Client-side size/type checks mirror the existing server limits; server-side validation remains authoritative.
