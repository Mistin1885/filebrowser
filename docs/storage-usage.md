# Storage usage management

Settings → Storage usage is available only to global administrators when team spaces are enabled. The sidebar, settings renderer and both API methods independently enforce this restriction. Space managers cannot inspect users' private storage through this feature.

## Interface

- My Files, Team Space and Trash summary cards; source filesystem capacity is separate.
- Users / Team Space tabs, current-level name search, largest/name/file-count ordering and 20-item pagination.
- Open a space, then folders; breadcrumbs return to ancestors. File rows show metadata only.
- Choose File data or Trash, and Allocated space or File size. Archived spaces and orphan account/group directories remain visible.
- Recalculate starts one background job. The previous snapshot remains usable while it runs. Scan failure does not replace a good snapshot.
- Existing theme tokens, Material Symbols and ExpandDropdown are reused. Narrow layouts turn table columns into labeled row details.

## Accounting

Only `FILEBROWSER_WORKSPACE_SOURCE/{personal,teams}/<id>` and corresponding directories under `FILEBROWSER_TRASH_PATH` are included. The default trash root remains the existing sibling `trash` directory. Configuration, databases, application caches and legacy files outside these managed roots are excluded.

Linux allocated space is `st_blocks * 512`, including directories themselves. Hard-linked regular files are counted once by device/inode across the scan, with later references marked accordingly. Their allocation is attributed to the first encountered path, so another path may show zero allocated space. Logical file size counts each path's length. Sparse files therefore differ between these metrics. Compression, filesystem snapshots and reflink shared extents are not uniquely attributed; this is not a quota/billing ledger. Other operating systems explicitly mark allocation as estimated logical size.

Trash includes payloads and recovery manifests, and currently displays their storage names. Shares create no additional copies in these roots. Symbolic links and special-file targets are not followed; inaccessible roots and partial directory reads are marked incomplete. Files can change during a scan, so this is a best-effort metadata snapshot rather than a filesystem transaction.

## Implementation and limits

`internal/workspaces/usage.go` owns the scanner, immutable snapshot and single-flight background service. The HTTP router starts the service against the configured source; it refreshes hourly. Snapshot metadata is persisted in the existing SQLite database's additive `workspace_usage` table, bound to both configured source and trash paths. Failed scans or persistence failures leave the previous snapshot intact. No file content is read or modified.

Traversal uses `os.Root`, rejects symlinks at each managed directory boundary, and verifies opened directory identities. A scan is limited to 250,000 visited entries, 128 levels and a 10-minute traversal budget; incomplete results are explicitly marked. The cache contains at most the bounded tree, and API responses contain one page of shallow metadata, never the full tree or host paths.

Endpoints (authenticated, administrator only):

- `GET /api/workspaces/usage`: status, summary and a paginated list.
- `POST /api/workspaces/usage`: enqueue/coalesce recalculation.
- GET filters: `kind=personal|teams`, `space=personal/<id>|teams/<id>`, `area=files|trash`, `path=<relative folder>`, `metric=allocated|bytes`, `sort=size|name|files`, `search`, `page`.

Folder lookups traverse cached nodes only; supplied paths never reach the filesystem. The client ignores superseded requests, polls active scans every five seconds and idle views once per minute.

## Validation

Backend coverage includes nested aggregation, trash separation, archived/orphan inclusion, symlink-root rejection, symlink targets, traversal rejection, scan limits, missing sources, sparse files, hard-link allocation, single-flight refresh, persisted snapshots, keeping prior results after failure, administrator-only access, pagination and shallow response boundaries. Frontend tests cover role-based navigation alongside existing workspace URL tests.

## Live verification — 2026-12-09 (Asia/Taipei)

- Full Go package tests passed for `internal/workspaces`, `internal/web`, `internal/state` and `internal/transcoding`.
- Frontend typecheck, 20 workspace/URL tests and production build passed.
- Computer-use review covered 1440×1000 desktop, 768×1024 tablet and 390×844 mobile; no horizontal document overflow at the tablet/mobile widths. Production was also checked at the native 1920px width in Traditional Chinese.
- Verified per-folder navigation, 26-file pagination, search, Users / Team Space switching, long-name wrapping, switching sparse-file metrics, and a manual refresh adding a newly created file while retaining prior results during the scan.
- Space Manager and ordinary User accounts both had no usage navigation entry. A guessed settings URL fell back to Profile; direct API navigation returned HTTP 403. POST denial is covered by backend tests.
- Test data and accounts were confined to the existing isolated preview. Its container was stopped after review. Production files and memberships were preserved.
- SQLite online backup passed `PRAGMA integrity_check`: `/data/filebrowser/backups/before-storage-usage-20261209T033956Z.sqlite`.
- Deploy Monitor execution: `6b18cdc3bdfbbb98ad4e88cb`, completed around 11:40. Runtime health was `running healthy`, and `/health` returned `{"message":"ok"}`.
- Retained runtime image: `filebrowser/filebrowser-20261209-116eac3bdcea:r5`; immutable image: `sha256:e5fbce10a9b7b11e581b62dea95e56625ebdd828cc796741d30383ee46426c7d`.
- Build tag: `filebrowser-local:usage-ecf1e8d811c1`.
- Base commit: `a731f3164f679a1f150180f8ae1f257de97f5f59`.
- Source fingerprint: `ecf1e8d811c10e8435be9fe9c7fdaa84e7b12d8a63ba0609c57850100189ff16` (sorted versioned/unignored files under backend, frontend, _docker and .dockerignore, path + NUL + content + NUL).
- Application version: `storage-usage-v1`; revision: `a731f316-worktree-ecf1e8d811c1`.

Screenshots: [production desktop](screenshots/storage-usage-desktop.jpg), [tablet](screenshots/storage-usage-tablet.jpg), [mobile](screenshots/storage-usage-mobile.jpg).

### Capacity display refinement — 2026-12-09 13:33 (Asia/Taipei)

Removed the introductory sentence and the capacity explanation. A theme-colored progress bar now shows available capacity as a percentage, with compact available/total values underneath. The percentage uses the existing filesystem-available value and stays independent of workspace totals. Desktop (1440×1000) and mobile (390×844) were visually verified with no horizontal overflow; typecheck and frontend build passed.

Deployed image: `filebrowser-local:usage-2ac9b23f8a4f`; retained runtime: `filebrowser/filebrowser-20261209-8afd207b3884:r6`, running healthy. Source fingerprint: `2ac9b23f8a4f18f1b4a0234083638ee697e681617f9a18acd34a171afb56a65a`.

Screenshots: [desktop](screenshots/storage-usage-progress-desktop.jpg), [mobile](screenshots/storage-usage-progress-mobile.jpg).

### List capacity meters — 2026-12-09 13:50 (Asia/Taipei)

The Files, Trash and Total columns now show the readable size, percentage and a theme-colored progress bar. Space overview percentages use the source disk capacity; folder entries use the current folder's selected metric. Nonzero percentages below 0.1% display `<0.1%` with a minimum visible marker; zero remains empty and unknown capacity displays an em dash. The shared UsageMeter component exposes accessible progress values and labels.

Frontend typecheck, locale type generation, production build and diff checks passed. Computer-use verification covered desktop (1440×1000), mobile (390×844), and folder navigation. Both viewport widths had no horizontal document overflow, and mobile rows retain the three labeled capacity columns.

Deploy Monitor execution: `6b18ec18bdfbbb98ad4e8ad5`. Build: `filebrowser-local:usage-7892913ec1c9`; retained runtime: `filebrowser/filebrowser-20261209-2017e509253a:r7`, running healthy. Application revision: `a731f316-worktree-7892913ec1c9`. Source fingerprint: `7892913ec1c98d34a81c6c280b557326b5168f74a68fdcfaf3b512c477b3ed9e`.

Screenshots: [desktop](screenshots/storage-usage-list-desktop.jpg), [mobile](screenshots/storage-usage-list-mobile.jpg).

### Two-line meter layout — 2026-12-09 13:55 (Asia/Taipei)

Each list meter now places size and parenthesized percentage on its first line (for example, `4.0 KB (<0.1%)`), followed by the progress bar on the second line. Frontend typecheck and production build passed. Actual desktop (1440×1000) and mobile (390×844) screenshots above were updated; mobile values remain on one line without horizontal document overflow.

Deploy Monitor execution: `6b18ed3fbdfbbb98ad4e8aea`. Build: `filebrowser-local:usage-288f80580f37`; retained runtime: `filebrowser/filebrowser-20261209-32c4344c6bd9:r8`, running healthy. Application revision: `a731f316-worktree-288f80580f37` (uncommitted changes on the same base). Source fingerprint: `288f80580f373a907a652d896f7b788adbc2bf612d658efddd63f5f16de127e1`.

### Column alignment and equal typography — 2026-12-09 14:00 (Asia/Taipei)

Header font sizing now applies to its child labels instead of the grid container, keeping column widths, gaps and padding identical to the body. Overview capacity columns use equal widths; total values and percentages use the same font size as other capacity values. The two-line meter layout remains unchanged.

Typecheck, frontend production build and diff checks passed. Browser review at 1440×1000 confirmed matching header/value right edges (1054, 1206 and 1358 pixels) and 16px value text. At 390×844, all three visible value strings fit their 101px columns at 14.4px with no horizontal overflow. Screenshots above were refreshed.

Deploy Monitor execution: `6b18ee68bdfbbb98ad4e8b00`. Build: `filebrowser-local:usage-344f6b905267`; retained runtime: `filebrowser/filebrowser-20261209-5434ef67c9db:r9`, running healthy. Revision: `a731f316-worktree-344f6b905267` (uncommitted). Source fingerprint: `344f6b9052672207d25608e35d66f6aa1acb966ddb6c38d0344f77c151d50a0b`.
