---
owner: release_manager
baseline: n/a
reviewed_at: 2026-12-10
status: current
canonical: repo/docs/GIT-WORKFLOW.md
---

# Git workflow

One repository, one module, one trunk. This document is the contract between the
people, the agents and the pipelines: which branches exist, where merges happen,
what may merge without a person, and who is allowed to do what.

## 1 The model

Trunk-based development with a release branch and immutable `rc` tags.

```
task/<id> ──squash──▶ develop ──cut──▶ release/0.4 ──merge──▶ master ──tag──▶ v0.4.0
     ▲                   │                  ▲   │                  │
     │                   │                  │   └── rc.N ──▶ staging│
     └── PR ─────────────┘                  │                      │
                                             └── cherry-pick ──────┘
```

- `develop` is the trunk. Everything integrates here first.
- `release/x.y` is the freeze: it is cut once per minor and accepts fixes only.
- `master` is the production line. It moves only on release and hotfix merges.
- `task/<id>` lives for hours or days, never weeks.

## 2 Branches

| Branch | Lives | Written by | Deploys to |
| --- | --- | --- | --- |
| `develop` | forever | PRs only; admins may bypass | dev, on every push |
| `task/<workflow>-<task>` | ≤ 2 days, deleted on merge | the task's engineer | nothing |
| `release/x.y` | from cut until 7 days after release | cherry-picks approved by release_manager | staging, one build per `rc.N` tag |
| `hotfix/x.y.z` | hours | maintainer | nothing |
| `master` | forever, protected | release and hotfix merges only | prod, by tag |

Branch names: `task/<workflow>-<task>` (for example `task-prd_delivery-i1`), or
`feat/...`, `fix/...`, `docs/...` when a human is working outside the engine.

## 3 Where merges happen

| # | Merge | Direction | Method | When | Who |
| --- | --- | --- | --- | --- | --- |
| 1 | Task into trunk | `task/*` → `develop` | **squash** — one task, one commit | many times a day | auto-merge after review |
| 2 | Cut the release | `develop` → `release/x.y` | branch point, not a merge | once per minor | release_manager |
| 3 | Release | `release/x.y` → `master` | **merge --no-ff**, keeps the boundary | once per release | release_manager |
| 4 | Hotfix | `hotfix/*` → `master` | merge --no-ff | as needed | release_manager |

Fixes during acceptance are **not** a merge: they are cherry-picks from `develop`
onto the release branch. `develop` stays the only place where original work
happens.

## 4 Auto-merge rules

| Target | Required checks | Required approval | Method | Auto-merge |
| --- | --- | --- | --- | --- |
| `develop` | all five CI jobs | 0 in phase A, 1 in phase C | squash | **on** |
| `release/x.y` | all five CI jobs | 0 in phase A, 1 in phase C | merge commit | **on** |
| `master` | all five CI jobs | 0 | merge --no-ff | **off** |

The five jobs are `build, vet, test`, `dependency licenses`, `readme links`,
`documentation assets` and `docs front-matter`.

`master` is the one deliberate exception. The merge into `master` *is* the release
act; the moment it happens must be chosen by a person, not by a green check.

**Phase A, one GitHub account.** GitHub does not let an author approve its own pull
request, so requiring an approval would stop every PR. Until the two bot accounts
exist (§10a), `develop` and `release/*` require zero approvals: the checks are the
gate, and the review rule is procedural — the review bot posts a `COMMENT` review
with its verdict, and only after that does the engineer arm auto-merge. Phase C
raises the approval count to one, and GitHub enforces the order itself.

A rejected review does not close the pull request. The engineer pushes more commits
to the same branch; auto-merge stays armed and completes once the review flips to
approved and the checks are green.

## 5 Flows

### 5.1 A task (engine: I1 → I2 → dev)

1. **engineer** branches `task/<workflow>-<task>` from `develop`.
2. Implements, runs the gates, writes `gate-report`, pushes the branch. The
   report is inline JSON and must carry `commit` (the branch head, 40 lowercase
   hex) and `branch` — this task's own `task/<workflow>-<task>`, optionally with
   a suffix (`-r2`, `-selfhost`); casing does not matter, matching is
   case-insensitive. A `pr` is checked when the report carries one (it must
   resolve to the same commit) but is not demanded: no definition field declares
   "this task opens a PR" yet, and an engineer's container has no GitHub
   credential. The engine refuses a submission whose branch is not the task's
   (a green build from a sibling workflow proves nothing) and whose report does
   not match that branch head; it never compares against `develop` (a squash
   merge rewrites the sha).
3. Opens a pull request into `develop` and puts the gate result in the description.
4. **review_bot** reviews the diff against `detailed-design`, checks that the
   gate report is real, and approves or asks for changes.
5. Only after the review is approved, the engineer arms **auto-merge (squash)**;
   when the checks are green GitHub squash-merges and deletes the branch.
6. Jenkins builds ten images from `develop` and deploys dev; `/healthz` must report
   the new `dev-<sha>`.

### 5.2 A release (release branch, rc tags)

1. **release_manager** cuts `release/x.y` from `develop`. This is the freeze:
   `develop` continues with the next minor.
2. Jenkins builds the release head, tags the image `vX.Y.0-rc.1`, deploys staging.
3. **qa** runs the acceptance suite against staging.
4. A defect found here takes the path in 5.3.
5. When staging is accepted, **release_manager** opens `release/x.y` → `master`
   and merges with `--no-ff`.
6. On `master`: `render-lock.sh vX.Y.0`, commit the lock, `check-lock.sh --pre-tag`,
   then `tag-release.sh vX.Y.0` and push the branch and the tag.
7. **sre** deploys the tag to production and verifies `/healthz`.
8. The release branch is deleted seven days after the release; a maintenance line
   is reopened from the tag if a patch is needed.

### 5.3 A fix during acceptance

1. Fix on `develop` first — the normal task flow, PR, auto-merge.
2. `git cherry-pick -x <sha>` onto `release/x.y`, in a pull request approved by
   release_manager.
3. Tag `vX.Y.0-rc.N+1` and redeploy staging.
4. Never develop directly on the release branch, and never merge `develop` into it:
   that would drag the next minor into the release.

### 5.4 A hotfix

1. **maintainer** branches `hotfix/x.y.z` from the tag that is running in production.
2. Fix, test, PR to `master`; release_manager approves and merges (auto-merge is off
   on `master`).
3. Tag `vX.Y.Z`, deploy, verify.
4. Cherry-pick the same commit back to `develop` so the next minor does not revert it.

### 5.5 Rollback

- **Staging**: deploy the previous `rc.N` image. The branch does not move.
- **Production**: deploy the previous release tag; `versions.lock` follows it back.
  Migrations must stay compatible with N-1, so destructive changes are split into
  "add" and "remove one release later".
- **Code**: revert the pull request on `develop`. Never rewrite a released tag.

## 6 Roles and permissions

| BU role | May do in git | May not |
| --- | --- | --- |
| product_owner | — | — |
| product_agent | — | — |
| architect | read code, review design, open docs PRs | change implementation |
| engineer (I1) | branch, commit, push, open PR, arm auto-merge | approve its own PR, merge to `master` |
| review_bot (I2) | review, approve or request changes | edit code, press merge (auto-merge does it) |
| qa | read a commit or tag, run tests | write to the repository |
| release_manager | cut release, approve cherry-picks, merge to `master`, tag, delete branches | change implementation |
| security | read dependencies and configuration | write to the repository |
| sre | deploy and roll back by tag | change code |
| maintainer | cut hotfix branches, triage | merge to `master` without release_manager |
| support | — | — |

The rule in one sentence: the author cannot approve, the approver cannot merge
(except for the release act), and the person who merges appears only at release
time.

## 7 Tags and versions

- `vX.Y.Z` is created on `master` only, after the lock is committed.
- `vX.Y.Z-rc.N` is created on the release branch for every staging build.
- Tags are immutable. A wrong tag is abandoned, not moved; the fix gets a new
  patch version.
- `versions.lock` records one commit and ten image digests; it is regenerated by
  `scripts/release/render-lock.sh` and never edited by hand.
- `nanoprotocol` has no version of its own: it is a package of the module.

## 8 Environments

| Environment | Branch or ref | Trigger |
| --- | --- | --- |
| dev | `develop` head | every push, Jenkins `Dev.NanoSec` |
| staging | `release/x.y` head, pinned to an `rc.N` tag | release_manager starts the build |
| prod | release tag `vX.Y.Z` | sre deploys the tag |

## 9 Exceptions

| Situation | Handling |
| --- | --- |
| CI failed | fix on the branch; never bypass or disable a check. A flake may be rerun; two consecutive failures mean a real defect |
| review requested changes | push to the same branch; do not open a second pull request |
| branch older than 2 days | rebase onto `develop` and continue; older than 5 days, close and reopen |
| merge conflict | the author resolves it by rebasing locally; conflicts are never resolved in the web editor |
| "one more feature" during acceptance | rejected for the release branch; it lands on `develop` and ships next minor |
| release branch drifted | cherry-pick only; never merge `develop` into it |
| wrong tag | abandon it, tag the next patch; never force-move a tag |

## 10 Configuration checklist

GitHub:

- enable **Allow auto-merge** on the repository;
- ruleset for `develop`: required checks (the five jobs), zero approvals in
  phase A, allow auto-merge, no force push;
- ruleset for `release/*`: same, zero approvals in phase A;
- `master`: required checks, zero approvals, **auto-merge disabled**, no force
  push, no deletion.
- commit identity in every clone:
  `git config user.name kobeyoung81` and
  `git config user.email kobeyoung81@gmail.com`. A commit from an address the
  account does not own is unattributed; with
  `require_extra_approval_for_unattributed_changes` switched on it blocks every
  pull request, and with it off the commit simply loses its author link.

### 10a Phase C: two bot accounts

Create `nanosec-dev-bot` (authors pull requests) and `nanosec-review-bot` (submits
`APPROVE`), invite both as collaborators with write access, and give each its own
token. Then raise the approval count on `develop` and `release/*` from 0 to 1 and
drop the "arm auto-merge only after review" rule — GitHub enforces it.

Jenkins:

- `Dev.NanoSec` already watches `develop` and builds/deploys;
- the staging job takes a ref parameter (`release/x.y` or `rc` tag) and builds it;
- the release job deploys a tag and verifies `/healthz`.

Business unit:

- I1 prompt: branch `task/<workflow>-<task>`, open a PR, arm auto-merge;
- I2 prompt: approve or request changes, never merge;
- release flow: add a task that cuts `release/x.y` (release_manager).

## 11 Command reference

```sh
# start a task
git switch develop && git pull
git switch -c task/prd_delivery-i1

# after the work is green
git push -u origin task/prd_delivery-i1
gh pr create --base develop --fill
gh pr merge --auto --squash

# cut a release
git switch develop && git pull
git switch -c release/0.4
git push -u origin release/0.4

# a fix during acceptance
git switch develop && git pull
# ... fix, PR, auto-merge ...
git switch release/0.4 && git pull
git cherry-pick -x <sha>
git push

# release
# on master, after merging release/0.4
scripts/release/render-lock.sh v0.4.0
git add versions.lock && git commit -m "release: v0.4.0"
scripts/release/check-lock.sh --pre-tag
scripts/release/tag-release.sh v0.4.0
git push origin master v0.4.0

# hotfix
git switch -c hotfix/0.4.1 v0.4.0
# ... fix, PR to master, merge, tag ...
git switch develop && git cherry-pick -x <sha>
```

## 12 Worktrees

Several tasks are often in flight at once, and a full checkout carries 25 MB of
working files plus a `.git` of its own. Both are avoided by keeping **one bare
repository** and giving each task a worktree on top of it: objects and refs
exist once, every task gets its own working directory, index and HEAD.

```
~/sharedspace/code/nanosec.git      bare: objects + refs, refs/remotes/origin/*
~/agents/<agent>/workspace/projects/nanosec/wt/<task>   one worktree per task
```

The bare repository may be read by everyone and written by nobody: it is only
ever the target of `fetch`, which is what makes sharing it safe. Worktrees live
inside the agent's own workspace, where its own clean-up rules apply.

### The first checkout on a machine

`wt.sh` lives in the repository, so the very first tree is an ordinary clone and
everything after it comes from the script:

```sh
git clone --depth 1 git@github.com:kobeyoung81/nanosec.git   # once, ~25 MB
cd nanosec && scripts/wt.sh init                             # create the bare repo, fetch
mkdir -p ../wt && scripts/wt.sh new <task>                    # every task after that
```

### Commands

```sh
scripts/wt.sh init                       # create the bare repo if needed, then fetch
scripts/wt.sh new prd_delivery-i1        # worktree on task/prd_delivery-i1 from origin/develop
scripts/wt.sh new rc-cherry-pick --from release/0.4
scripts/wt.sh ls                         # every worktree with its branch
scripts/wt.sh rm prd_delivery-i1         # remove; unmerged commits keep the branch
scripts/wt.sh prune                      # forget worktrees whose directory is gone
```

`WT_MIRROR`, `WT_ROOT` and `WT_ORIGIN` override the paths; `WT_GIT_NAME` and
`WT_GIT_EMAIL` override the identity that `new` writes into the worktree (the
default is the identity §10 requires, because a worktree otherwise inherits
the machine-wide one and the develop ruleset rejects it).

### Discipline

- **One worktree per branch.** Git refuses to check a branch out twice, which is
  the point: two tasks in one tree would share an index and a HEAD.
- **`rm` before you move on.** A worktree is a registration in the bare repo; a
  directory deleted by hand leaves a prunable entry until `wt.sh prune`.
- **The branch survives unmerged work.** `rm` deletes the branch only when some
  `origin/*` ref already contains it; otherwise it prints the branch name and
  leaves it in the bare repo for a `push` or a `cherry-pick` later.
- **`node_modules` is per worktree.** `npm ci` is 174 MB per tree; install it
  only in the worktree that runs the frontend tests.
- **Nothing but a commit crosses trees.** Fetch and push are the only ways in and
  out, exactly as with a separate clone.
- **No permission boundary.** Every agent runs as the same operating-system user;
  worktrees separate working state, not authority. Write only in your own
  `wt/` directory.
