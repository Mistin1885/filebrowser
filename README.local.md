# Local trial deployment

The team-spaces trial builds the local checkout with `_docker/Dockerfile`.
The current storage-usage trial is based on `a731f3164f679a1f150180f8ae1f257de97f5f59`,
plus the uncommitted storage-usage changes. See [Team Spaces v1](docs/team-spaces-v1.md)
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
| `/data/filebrowser/trash` | Recoverable deleted workspace files |
| `/data/filebrowser/backups` | Local database backups |
| `/data/filebrowser/cache` | Index/preview/download cache |
| `/data/filebrowser/tmp` | Temporary application files |

The container mounts `/data/filebrowser` at `/persist`. Its startup wrapper creates
missing directories and the initial configuration, then starts File Browser as
UID/GID 1000. Existing configuration and files are preserved. Only `files` is
exposed as an application source; the database and configuration are outside it.

Password authentication is enabled and public signup is disabled. To set the
password administrator's credential, copy `.env.example` to `.env` and set
`FILEBROWSER_ADMIN_PASSWORD` to a unique password of at least 12 characters.
For a Git-based Deploy Monitor deployment, set the same variable in its
**Environment** panel. `compose.local.yaml` passes it into the container.
Recreate the service to apply changes. A set password is applied at startup,
including for an existing password administrator. With the variable empty,
FileBrowser keeps the existing password or generates an initial one on a
fresh database and writes it to the deployment's **Log**. Keep `.env` private.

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

## Cloudflare Access with GitHub

Authentication defaults to `FILEBROWSER_AUTH_MODE=local`. To use GitHub for
regular users, create a Cloudflare Access self-hosted application for the
FileBrowser hostname. Enable GitHub as its only identity provider and set an
Allow policy for your intended users or GitHub organization. Copy its
Application Audience (AUD) Tag. Forward the `Cf-Access-Jwt-Assertion` request
header through the reverse proxy. The origin validates the token signature,
audience, issuer and expiry, and confirms the GitHub provider with Access.

Set these values in the FileBrowser deployment environment:

```dotenv
FILEBROWSER_AUTH_MODE=cloudflare
CF_TEAM_DOMAIN=your-team.cloudflareaccess.com
CF_ACCESS_AUD=your-filebrowser-application-audience
```

With `compose.local.yaml`, pass them from the shell or a Compose environment
file before rebuilding and recreating the service. With Deploy Monitor's
image-only Compose, add them under `services.filebrowser.environment` (or pass
them through with Compose interpolation from the **Environment** panel)
and deploy an image built from this checkout. In the image-only definition, also
pass through `FILEBROWSER_ADMIN_PASSWORD` if using it and `CF_GITHUB_ID_MAP`
if required for profile lookup.

- Staff open the Access-protected hostname and choose **Sign in with GitHub**.
  Their first login creates an ordinary account. In **Settings → Groups & space
  permissions**, an administrator can enable **Default space for new GitHub users**
  on one active Team Space. Newly created GitHub accounts join that space as
  Editors. Administrators can then change each member's role or remove them.
  Future sign-ins preserve those changes. Existing users can be added manually.
- The header and user management display the verified GitHub login. FileBrowser
  looks it up by numeric GitHub user ID when Access supplies one. Existing
  sessions with a missing name retry the lookup when the user reloads the app.
  If Access returns neither the ID nor the login, configure the optional
  `CF_GITHUB_ID_MAP='{"access-user-uuid":12345678}'` mapping. An unavailable
  lookup leaves the last known name or shows a generated handle instead of
  email. The local account ID, files and memberships stay associated with the
  same verified Access identity.
- In **Settings → Users → Edit → Permissions**, a FileBrowser administrator can
  grant another account **Administrator**. A promoted GitHub account continues
  signing in with GitHub.
- The configured password administrator (`admin` by default) chooses
  **Administrator password login** with the existing password and MFA. To use
  password login independently of the public hostname's Access policy, open
  the loopback origin on the host or use an SSH local port forward. The
  public hostname applies Cloudflare's policy before FileBrowser sees a request.
- Cloudflare accounts are bound to the verified Access subject. A matching
  username or email does not link a pre-existing password account, and its
  files and memberships stay with that account. In Cloudflare mode,
  non-admin password accounts and their old sessions cannot sign in, signup
  is disabled, and the Users page does not offer manual account creation.
- To revoke a person's ability to sign in, remove their access in Cloudflare
  and revoke their Access session. FileBrowser's account deletion does not
  remove their eligibility under the Cloudflare policy.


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

### Storage usage

Administrators can open **Settings → Storage usage** to inspect My Files and Team Space usage, drill into folders, and view trash separately. Background scans refresh hourly; **Recalculate** updates the cached snapshot on demand. Existing accounts, memberships and files are preserved. See [storage usage details](docs/storage-usage.md) for accounting semantics, scan limits and verification.

Verified on 2026-12-09 at 11:40 (Asia/Taipei): retained runtime `filebrowser/filebrowser-20261209-116eac3bdcea:r5`, build `filebrowser-local:usage-ecf1e8d811c1`, application `storage-usage-v1`. Container and HTTP health checks passed.

Capacity display updated on 2026-12-09 at 13:33 (Asia/Taipei): `filebrowser-local:usage-2ac9b23f8a4f`, retained runtime `filebrowser/filebrowser-20261209-8afd207b3884:r6` (healthy). Available capacity is displayed as a percentage bar; introductory/help sentences above the list were removed.

List capacity meters updated on 2026-12-09 at 13:50 (Asia/Taipei): `filebrowser-local:usage-7892913ec1c9`, retained runtime `filebrowser/filebrowser-20261209-2017e509253a:r7` (healthy). Files, Trash and Total retain readable sizes and now include percentage bars. Desktop/mobile layout and folder navigation were verified in the browser.

Two-line list layout verified on 2026-12-09 at 13:55 (Asia/Taipei): `filebrowser-local:usage-288f80580f37`, retained runtime `filebrowser/filebrowser-20261209-32c4344c6bd9:r8` (healthy). Size and parenthesized percentage share the first line; the second line is the progress bar. Desktop/mobile screenshots were refreshed.

Column alignment and equal capacity/percentage typography verified on 2026-12-09 at 14:00 (Asia/Taipei): `filebrowser-local:usage-344f6b905267`, retained runtime `filebrowser/filebrowser-20261209-5434ef67c9db:r9` (healthy). Desktop and mobile checks passed.
