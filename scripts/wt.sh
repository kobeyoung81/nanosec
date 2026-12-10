#!/usr/bin/env bash
# Task worktrees on top of one shared bare repository.
#
# One object store, one working tree per task: an agent never copies 25 MB of
# checkout per task, and nothing but a commit crosses between trees.
#
#   scripts/wt.sh init                      # create the bare repo and fetch
#   scripts/wt.sh new <task> [--from <ref>] # worktree on task/<task>
#   scripts/wt.sh ls                        # every worktree, with its branch
#   scripts/wt.sh rm <task> [--force]       # remove a worktree, keep unmerged work
#   scripts/wt.sh prune                     # drop registrations of deleted dirs
#
# Environment: WT_MIRROR (bare repo), WT_ROOT (where worktrees live),
# WT_ORIGIN (remote URL used when the bare repo is created).
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)

mirror=${WT_MIRROR:-$HOME/sharedspace/code/nanosec.git}
origin_url=${WT_ORIGIN:-}

# A checkout lives at <projects>/<name>; its worktrees sit in <projects>/<name>/wt.
# Running this script from inside a task worktree finds the same wt directory.
case "$root" in
  */wt/*) wt_default=$(cd "$(dirname "$root")" && pwd) ;;
  *)      wt_default=$(cd "$root/.." && pwd)/wt ;;
esac
wt_root=${WT_ROOT:-$wt_default}
[ -d "$wt_root" ] && wt_root=$(cd "$wt_root" && pwd)

git_name=${WT_GIT_NAME:-kobeyoung81}
git_email=${WT_GIT_EMAIL:-kobeyoung81@gmail.com}

die() { printf 'wt: %s\n' "$*" >&2; exit 1; }

need_mirror() {
  [ -d "$mirror" ] || die "no bare repo at $mirror (run: $0 init)"
  [ "$(git -C "$mirror" rev-parse --is-bare-repository)" = true ] \
    || die "$mirror is a worktree, not a bare repository"
}

# Several agents fetch the same object store; a lost race is not a failure.
fetch() {
  git -C "$mirror" fetch --prune origin 2>/dev/null && return 0
  sleep 2
  git -C "$mirror" fetch --prune origin
}

branch_of() {  # path -> branch name, "detached" when it is not on a branch
  git -C "$1" symbolic-ref --quiet --short HEAD || echo detached
}

cmd_init() {
  [ -n "$origin_url" ] || origin_url=$(git -C "$root" remote get-url origin 2>/dev/null || true)
  [ -n "$origin_url" ] || die "no origin remote; set WT_ORIGIN"

  if [ ! -d "$mirror" ]; then
    mkdir -p "$(dirname "$mirror")"
    git init --quiet --bare "$mirror"
    git -C "$mirror" remote add origin "$origin_url"
    echo "created bare repo $mirror (origin $origin_url)"
  fi
  need_mirror

  # Track branches only, and never let a fetch rewrite a branch that a worktree
  # has checked out: refs stay under refs/remotes/origin/*.
  git -C "$mirror" config remote.origin.url "$origin_url"
  git -C "$mirror" config remote.origin.fetch '+refs/heads/*:refs/remotes/origin/*'
  git -C "$mirror" config remote.origin.tagOpt --no-tags
  git -C "$mirror" config gc.auto 0

  fetch
  echo "fetched $(git -C "$mirror" for-each-ref --format='%(refname:short)' refs/remotes/origin \
        | wc -l | tr -d ' ') remote branches into $mirror"
}

cmd_new() {
  need_mirror
  local task=${1:-} from=develop name dir base
  [ -n "$task" ] || die "usage: $0 new <task> [--from <ref>]"
  shift
  while [ $# -gt 0 ]; do
    case "$1" in
      --from) [ $# -ge 2 ] || die "--from needs a ref"; from=$2; shift 2 ;;
      --from=*) from=${1#--from=}; shift ;;
      *) die "unknown argument: $1" ;;
    esac
  done

  name=$task
  case "$name" in */*) ;; *) name=task/$name ;; esac

  mkdir -p "$wt_root"
  wt_root=$(cd "$wt_root" && pwd)
  dir=$wt_root/$task
  [ ! -e "$dir" ] || die "$dir already exists"
  base=$from
  case "$base" in
    origin/*|refs/*) ;;
    *) base=origin/$from ;;
  esac
  git -C "$mirror" rev-parse --verify --quiet "$base^{commit}" >/dev/null \
    || die "unknown base $base (try: $0 init)"

  fetch
  git -C "$mirror" worktree add --quiet -b "$name" "$dir" "$base"

  # Worktrees start from the global config, which may hold an address the
  # develop ruleset refuses. Set the one the repository expects.
  git -C "$dir" config user.name "$git_name"
  git -C "$dir" config user.email "$git_email"

  printf 'worktree %s\n  branch %s (from %s)\n  identity %s <%s>\n' \
    "$dir" "$name" "$base" "$git_name" "$git_email"
}

cmd_ls() {
  need_mirror
  # The bare repository itself is always the first entry; bare worktrees are not
  # something anyone checks out.
  git -C "$mirror" worktree list --porcelain | awk '
    /^worktree /{ path = substr($0, 10); branch = "detached"; bare = 0 }
    /^bare$/    { bare = 1 }
    /^branch /  { branch = substr($0, 8); sub("refs/heads/", "", branch) }
    /^$/        { if (!bare && path != "") printf "%-28s %s\n", branch, path; path = "" }
    END         { if (!bare && path != "") printf "%-28s %s\n", branch, path }'
}

cmd_rm() {
  need_mirror
  local task=${1:-} force=0 dir name
  [ -n "$task" ] || die "usage: $0 rm <task> [--force]"
  shift
  [ "${1:-}" = --force ] && force=1
  dir=$wt_root/$task
  [ -d "$dir" ] || die "no worktree at $dir"
  name=$(branch_of "$dir")

  if [ "$force" -eq 0 ] && [ -n "$(git -C "$dir" status --porcelain)" ]; then
    die "$dir has uncommitted changes (commit or --force)"
  fi

  if [ "$force" -eq 1 ]; then
    git -C "$mirror" worktree remove --force "$dir"
  else
    git -C "$mirror" worktree remove "$dir"
  fi
  if [ "$name" != detached ]; then
    # Drop the branch only when a remote ref already has those commits; work
    # that exists nowhere else stays as a branch of the bare repo.
    if [ -n "$(git -C "$mirror" for-each-ref --contains "$name" \
              --format='%(refname)' refs/remotes/origin)" ]; then
      git -C "$mirror" branch -D "$name" >/dev/null
      echo "removed branch $name"
    else
      echo "kept branch $name (commits are not merged and not pushed)"
    fi
  fi
  echo "removed worktree $dir"
}

cmd_prune() {
  need_mirror
  git -C "$mirror" worktree prune -v
  cmd_ls
}

case "${1:-}" in
  init)  cmd_init ;;
  new)   shift; cmd_new "$@" ;;
  ls)    cmd_ls ;;
  rm)    shift; cmd_rm "$@" ;;
  prune) cmd_prune ;;
  *) sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//'; exit 1 ;;
esac
