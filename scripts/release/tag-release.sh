#!/usr/bin/env bash
# Usage: tag-release.sh v0.2.0
#
# One tag for the whole repository. The images for that commit must already be
# built and pushed; this script only records the commit.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"

release=${1:-}
[[ "$release" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$ ]] ||
  { echo "tag-release: usage: tag-release.sh vX.Y.Z" >&2; exit 2; }

[ -z "$(git status --porcelain)" ] || { echo "tag-release: working tree is dirty" >&2; exit 1; }
git rev-parse -q --verify "refs/tags/$release" >/dev/null && { echo "tag-release: $release exists" >&2; exit 1; }

git tag -a "$release" -m "NanoSec $release"
echo "tagged $release at $(git rev-parse --short HEAD)"
echo "push it with: git push origin $release"
