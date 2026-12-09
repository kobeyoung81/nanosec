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

if [ -z "$(git status --porcelain)" ]; then ok "working tree clean"; else bad "working tree has uncommitted changes"; fi

branch=$(git rev-parse --abbrev-ref HEAD)
case "$branch" in
  master|develop) ok "branch $branch" ;;
  *) bad "branch $branch is neither master nor develop" ;;
esac

if git var GIT_COMMITTER_IDENT >/dev/null 2>&1; then ok "git identity"; else bad "git identity is not set"; fi

echo
[ $fail -eq 0 ] && echo "preflight: ok" || { echo "preflight: failed" >&2; exit 1; }
