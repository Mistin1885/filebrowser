# Local trial deployment

The team-spaces trial builds the local checkout with `_docker/Dockerfile`.
The base revision is `1672af6a6ffc0ee59601e46e74e019f13e78365e`, plus the current
uncommitted team-spaces changes. See [Team Spaces v1](docs/team-spaces-v1.md)
for the role model, data layout and current limitations.

Deploy Monitor’s **Compose editor** uses the same runtime settings with an image-only definition (no build block, `pull_policy: never`):

- Deployment: `filebrowser`
- Server: `Local`
- Owner group: `Admins`
- Pre Build Images: enabled; Pre Pull Images: disabled for locally built images
- URL: http://127.0.0.1:18082/
- Memory limit: 1 GiB

## Persistent storage

| Host location | Purpose |
| --- | --- |
| `/data/filebrowser/files` | Files visible in the web interface |
| `/data/filebrowser/config.yaml` | Application configuration |
| `/data/filebrowser/state` | User, sharing and other application database state |
| `/data/filebrowser/cache` | Index/preview/download cache |
| `/data/filebrowser/tmp` | Temporary application files |

The container mounts `/data/filebrowser` at `/persist`. Its startup wrapper creates
missing directories and the initial configuration, then starts File Browser as
UID/GID 1000. Existing configuration and files are preserved. Only `files` is
exposed as an application source; the database and configuration are outside it.

Password authentication is enabled and public signup is disabled. File Browser
generates an initial `admin` password on first startup; find it in the deployment's
**Log** tab. It is not stored in this repository or in Compose. Change it in the
application after signing in.

## Original deployment verification (2026-12-08 morning, Asia/Taipei)

- Deploy Monitor completed the source build and started the container at 09:20.
- Retained runtime image: `filebrowser/filebrowser-20261208-acc241f6ceb4:r1`.
- Container: `filebrowser-filebrowser-1`; service status: running and healthy.
- Docker health checks returned `{"message":"ok"}` with exit code 0.
- The browser loaded the login page and accepted the generated admin credential.
  The user completed the required first-login password change.
- The host data directory contains configuration, SQLite database, cache and temp
  directories. Created and edited `deployment-check.txt` through the browser;
  its 161-byte content exactly matches the host file at
  `/data/filebrowser/files/deployment-check.txt`, and persists after page reload.
- No application source changes, commits or pushes were made. This README and
  `compose.local.yaml` are local uncommitted deployment files.

## Operations

Use the deployment's **Deploy**, **Log**, **Services** and **History** controls.
History restores images, not application data. Back up the complete host data
directory while the application is stopped for a consistent database backup.

For standalone use on a Docker-enabled host:

```bash
docker compose -p filebrowser -f compose.local.yaml up -d --build
docker compose -p filebrowser -f compose.local.yaml logs filebrowser
```

Use either Deploy Monitor or the standalone commands to manage this Compose
project; do not launch a second copy against the same database. The listener is
bound to loopback for this local trial. No Cloudflare route is configured here.

The maintained Compose builds the local checkout. Deploy Monitor’s image-only Compose uses the resulting immutable local image tag; rebuild and update that tag for subsequent releases. Never redeploy the original remote Git context when validating uncommitted changes.


## Team Spaces deployment verification (2026-12-08 16:29, Asia/Taipei)

- Source: base revision `1672af6a6ffc0ee59601e46e74e019f13e78365e` plus uncommitted changes.
- Source fingerprint: `5a52f508f1266ca38952b184a91c6a78a6e240fc32f2a2e08843089e77af6729` (versioned/unignored source files under backend, frontend, _docker, and .dockerignore; excludes directory gitlinks).
- Built image: `filebrowser-local:team-v1-5a52f508f126`.
- Runtime retained image: `filebrowser/filebrowser-20261208-d9380be9a1f8:r3`.
- Verified immutable image ID: `sha256:2f515e445cbe50eb33e8cffc849b26c73d3943818e9a330c09e9b1d60d0cbbf9`.
- Deploy Monitor execution: `6b17bfdebdfbbb98ad4e76c2`.
- Container: running / healthy. `/health` returned `{"message":"ok"}`.
- Binary reports `team-spaces-v1`, revision `1672af6-worktree-5a52f508f126`.
- Existing `deployment-check.txt` remains at the original location, 161 bytes; no legacy content was moved.
- Before activation, stopped the original service and backed up `state/` and `config.yaml` to `/data/filebrowser/backups/pre-team-spaces-20261208-1625.tgz`, then restarted it before deploying.
- Isolated browser checks passed for admin/manager/user settings, multi-group roles, Viewer restrictions, Editor folder creation, trash/restore, and personal sharing to a named recipient. The temporary preview container is stopped.
- Production admin verification was completed during the UI revision below; synthetic preview credentials are separate from production credentials.
- No commit or push performed.

## UI revision verification (2026-12-08, Asia/Taipei)

- Built from the same base revision plus the uncommitted Team Spaces and UI changes.
- Source fingerprint: `ce456a095102527e0f9844b2f17575a078ca0e3eaf7a019d50e07b180933b306`.
- Build context: this checkout; Dockerfile: `_docker/Dockerfile`; runtime definition: `compose.local.yaml` (Deploy Monitor uses the image-only equivalent).
- Built image: `filebrowser-local:team-ui-ce456a095102`.
- Runtime retained image: `filebrowser/filebrowser-20261208-184c34a7306d:r4`.
- Immutable image: `sha256:b5a4b85d7f2e5add2b6857f8e7e91d8c242b3601999c702dce75291ca2e07b3d`.
- Deploy Monitor execution: `6b17c81abdfbbb98ad4e7750`, 17:04:26. Compose recreated and started the container successfully; separate Docker build completed before this execution.
- Running container reports healthy; `/health` returns `{"message":"ok"}`.
- Production browser confirmed the independent group settings page and retained Test/Test2 memberships. No production membership edits were made for testing.
- See [UI verification](docs/team-spaces-ui-review.md) for actual browser screenshots and responsive checks.
- No commit or push performed.
