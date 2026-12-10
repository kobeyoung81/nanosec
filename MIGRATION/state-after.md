# Migration state after the cutover (2026-12-09)

| Repository | GitHub | Gitee |
| --- | --- | --- |
| `nanosec` (new) | public, AGPL-3.0; `master` at `93f69ec` (PR #1 merged), `develop` ahead | public; `master` at `93f69ec` |
| `nanosec-super-legacy` | private, archived | private, issues off |
| `nanoagent-mono-legacy` … `nanoprotocol-mono-legacy` (12) | private, archived | private, issues off |

Notes:

- The suffix is `-mono-legacy`, not `-legacy`: six `-legacy` names were already
  taken on Gitee by older, unrelated repositories, so both platforms use the
  longer suffix to stay consistent.
- Gitee has no `archived` field; private + `has_issues=false` + a migration
  description is the closest equivalent.
- Anonymous `git ls-remote` against every legacy URL now asks for credentials;
  the new repository is readable anonymously on both platforms.
- The Gitee mirror of the new repository is a **Pull** mirror (GitHub → Gitee),
  configured in the Gitee repository settings on 2026-12-09; Gitee exposes no API
  for mirror settings, so it is a manual step. The old twelve Jenkins mirror jobs
  are disabled.

## CI on the new repository

The first runs caught three things a local build cannot: the vendored go-workwx
fork had no LICENSE file (upstream is MIT, restored), `go-licenses` reported the
module's own AGPL packages as dependencies (now `--ignore`d), and the timing
tests flake on a small runner (`-p 1`). `master` is green at `93f69ec`.

## Jenkins (2026-12-09)

- `Dev.NanoSec` and `Dev.NanoSecDeploy` now check out
  `https://github.com/kobeyoung81/nanosec.git` on `develop`; the other three
  (promote, release, rollback) keep `master` and take a tag parameter.
- All five had their Gitee SSH credential removed: the new repository is public.
- `mirror/*` (12 jobs) and `Ops.MirrorFullResync` are disabled.
- First dev build `dev-a0326f5`: L1 (build/vet/test in the base-go container)
  green, ten images built, deployed; `/healthz` on dev and staging both report
  `dev-a0326f5` after a promote.
- Three workspace leftovers had to be handled in `scripts/ci/dev-build.sh`
  because Jenkins reuses the directory: a stale `go.work`, twelve stale
  per-service `go.mod`/`go.sum`, and a rewritten `docker-compose.yml` (restored
  before the preflight).

## Git workflow rollout (2026-12-10)

- GitHub rulesets: `develop` (id 29159294) and `release/*` (id 29159296) — five
  required checks, no force push, no deletion, zero approvals in phase A; admins
  may bypass. Repository `allow_auto_merge=true`; `master` keeps 0 approvals and
  auto-merge stays off.
- Jenkins `Build.ReleaseCandidate` (REF/VERSION/RC): builds `rc-<N>-<sha>` from a
  release branch and writes `dev-secrets/rc.tag`; `PromoteToStaging` now reads
  `rc.tag` first and falls back to `dev.tag`.
- First release line: `release/0.2`, candidate `v0.2.0-rc.1` (`rc-1-06b2b05`);
  staging reports `rc-1-06b2b05` on `/healthz`.
- BU `nanosec` v5: I1 names the task branch and arms auto-merge only after review;
  I2 reviews with a COMMENT (single GitHub account) and never merges.

Auto-merge proof: this line exists to watch a pull request merge itself once the checks pass.

## Task worktrees (2026-12-10)

A checkout per task was 25 MB of working files plus its own `.git`; both are now
shared. One bare repository holds the objects and refs, every task gets a
worktree on top of it.

- Bare repository: `~/sharedspace/code/nanosec.git` (7.8 MB; only
  `refs/remotes/origin/*`, because a fetch must never rewrite a branch that a
  worktree has checked out).
- Worktrees: `~/agents/<agent>/workspace/projects/nanosec/wt/<task>`, created by
  `scripts/wt.sh` (`init` / `new` / `ls` / `rm` / `prune`), merged as `24706e7`
  (PR #11) together with `docs/GIT-WORKFLOW.md` §12.
- `wt.sh new` writes `kobeyoung81 <kobeyoung81@gmail.com>` into the worktree: the
  machine-wide identity is a different address, and the develop ruleset rejects
  unattributed commits.
- `rm` deletes the branch only when an `origin/*` ref already contains it;
  otherwise it keeps the branch and says so.

## Browser service (2026-12-10)

`deploy/browser/` (merged as `97ec8ce`, PR #12, plus `fix(deploy)` in PR #13)
runs one long-lived container on devserver: Xvfb with a headed Chromium, x11vnc +
noVNC for a person to watch and log in, and `@playwright/mcp` attached over CDP.

- Image `nanosec/browser-service:1` from `mcr.microsoft.com/playwright:v1.65.2-jammy`
  with `@playwright/mcp@0.0.86`; container `nanosec-browser`, `restart:
  unless-stopped`, `shm_size: 1gb`, profile volume `browser-profile` on `/data`.
- Ports: 8931 MCP over HTTP (nginx requires `Authorization: Bearer
  $BROWSER_MCP_TOKEN`, otherwise 401) and 6080 noVNC (`/vnc.html`). The MCP server
  itself listens on `127.0.0.1:8932` inside the container and is not published.
- Files: `GET /files/<name>` on 8931 serves `/data/output/<name>` (screenshots,
  page snapshots, console logs) read-only, one path segment, behind the same
  Bearer check as `/mcp`; without the token it is 401, and there is no listing.
  This is how an agent carries a screenshot out of the container:
  `curl -H "Authorization: Bearer $BROWSER_MCP_TOKEN" \
  http://devserver.zwm.home:8931/files/page-<ts>.yml -o <local path>`.
- Retention: `entrypoint.sh` deletes files under `/data/output` older than 7 days
  on every start and logs `pruned N files older than 7 days from /data/output`.
- Secrets: `/var/jenkins_home/dev-secrets/browser.env` (0600, generated by the job
  on its first run, never printed). Read the token with
  `docker exec nanosec-browser printenv BROWSER_MCP_TOKEN`.
- Jenkins `Ops.BrowserService` (`ACTION=up|down|logs`, checks out `develop`) builds
  and starts it; builds #2 and #3 finished SUCCESS. Its health probes run with
  `docker exec`, because Jenkins itself is a container and `127.0.0.1:8931` there
  is Jenkins, not the host.
- Verified on devserver: `/healthz` 200, `/vnc.html` 200, `/mcp` without the token
  401, `initialize` with the token 200 (`serverInfo: Playwright
  1.66.0-alpha-2026-11-18`), `tools/list` 25 browser tools.
- `entrypoint.sh` waits on the MCP process and traps TERM to stop Chromium first:
  Chromium writes `/data/profile/Default/Cookies` only on a clean exit, so without
  the trap a container stop lost any login made in the previous ~30 seconds. After
  the fix a cookie set and a stop one second later still reads back after a start.

Known flake (not caused by this work, not fixed): `nanoagent/internal/hypervisor`
`TestServeStreamedPipesTheUpload` gives the answer 5 seconds (`tunnel_stream_test.go:166`)
after streaming 1 MB; on a loaded machine it times out (7 of 8 runs red with eight
copies in parallel locally, and it blocked PR #12 three times).

## Business unit task lifecycle (2026-12-10)

Claiming is gone. A task belongs to the seat its definition names, so delivery is
assignment: the engine writes the owner instead of offering the task to whoever
asks for it first.

| State | Meaning | Lease | When it expires |
| --- | --- | --- | --- |
| `ready` | waiting for dispatch, or a person's task waiting in their inbox | — | — |
| `assigned` | delivered to the seat's agent, not acknowledged yet | 5 minutes | back to `ready`, dispatched again; past the attempt cap it stays `ready` with `dispatch_error` set |
| `in_progress` | acknowledged, being worked on | 2 hours, renewed by every asset write | marked `stalled` and reported; **never taken away**, because the work already produced would be lost |
| `completed` | submitted | — | — |

- `task_ack` replaces `task_claim`: only the assignee may acknowledge, and nothing
  can be written or submitted before it. `task_release` is gone with it — a task
  comes back through a `revise` edge in the definition, or the instance is cancelled.
- A person's seat needs no acknowledgement: the task is assigned to the bound user
  when it is activated and can be submitted straight from `ready`.
- Ledgers written before this change still replay: `Replay` keeps reading
  `task.claimed` / `task.released` and now also `task.assigned` / `task.acked`.
