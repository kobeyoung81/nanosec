#!/usr/bin/env bash
# Checks that must hold before a release build: one repository, clean tree, a
# branch that is allowed to release, and a git identity to sign the tag with.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"

fail=0
ok()  { printf 'ok    %s\n' "$*"; }
bad() { printf 'FAIL  %s\n' "$*"; fail=1; }

[ -f go.mod ] && ok "single Go module" || bad "go.mod is missing (this is not the monorepo)"
[ ! -f .gitmodules ] && ok "no submodules" || bad ".gitmodules still exists"
[ ! -f go.work ] && ok "no go.work" || bad "go.work is a leftover from the submodule era"
n=$(find . -name go.mod | wc -l | tr -d ' ')
[ "$n" = "2" ] && ok "two go.mod (root + go-workwx)" || bad "found $n go.mod; stale submodule files break ./..."

# Untracked build leftovers (node_modules, dist) are not a reason to stop; a
# tracked modification is.
if [ -z "$(git status --porcelain --untracked-files=no)" ]; then ok "working tree clean"; else bad "working tree has uncommitted changes"; fi

branch=$(git rev-parse --abbrev-ref HEAD)
case "$branch" in
  master|develop) ok "branch $branch" ;;
  HEAD)
    # Jenkins checks out a commit, not a branch. Accept a detached HEAD that is
    # exactly one of the two integration branches.
    if [ "$(git rev-parse HEAD)" = "$(git rev-parse origin/develop 2>/dev/null)" ] ||
       [ "$(git rev-parse HEAD)" = "$(git rev-parse origin/master 2>/dev/null)" ]; then
      ok "detached HEAD at an integration branch"
    else
      bad "detached HEAD is not origin/develop or origin/master"
    fi ;;
  *) bad "branch $branch is neither master nor develop" ;;
esac

if git var GIT_COMMITTER_IDENT >/dev/null 2>&1; then ok "git identity"; else bad "git identity is not set"; fi

echo
[ $fail -eq 0 ] && echo "preflight: ok" || { echo "preflight: failed" >&2; exit 1; }
