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
