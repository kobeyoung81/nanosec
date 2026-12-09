#!/usr/bin/env bash
# Verify that versions.lock describes this checkout and that every image it
# names is present locally.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
[ -f versions.lock ] || { echo "check-lock: versions.lock is missing" >&2; exit 1; }
command -v jq >/dev/null || { echo "check-lock: jq is required" >&2; exit 1; }

release=$(jq -r '.release' versions.lock)
tag=$(jq -r '.repo.tag // .superproject.tag // empty' versions.lock)
[ -n "$tag" ] || { echo "check-lock: lock has no repo tag" >&2; exit 1; }
git rev-parse -q --verify "refs/tags/$tag" >/dev/null || { echo "check-lock: tag $tag is missing" >&2; exit 1; }
[ "$(git rev-parse "$tag^{commit}")" = "$(git rev-parse HEAD)" ] ||
  { echo "check-lock: HEAD is not $tag" >&2; exit 1; }

fail=0
for svc in $(jq -r '.services | keys[]' versions.lock); do
  image=$(jq -r --arg s "$svc" '.services[$s].image' versions.lock)
  docker image inspect "$image" >/dev/null 2>&1 || { echo "  missing $image" >&2; fail=1; continue; }
  echo "  ok $svc $image"
done
[ $fail -eq 0 ] || exit 1
echo "check-lock: $release is consistent"
