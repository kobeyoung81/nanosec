#!/usr/bin/env bash
# Usage: render-lock.sh <release-tag>   (for example: v0.2.0)
#
# Writes versions.lock for a single-repository release: every service comes from
# the same commit and carries the same version. Images must already exist
# locally with their digests pushed; a missing image is an error.
set -euo pipefail
release=${1:?usage: render-lock.sh <release-tag>}
root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"

SERVICES=(nanoagent nanoadmin nanoartifacts nanoauth nanobus nanobusiness nanogateway nanoportal nanoprovisioner nanoworkspace)
REGISTRY=${REGISTRY:-docker.io/kobeyoung81}
version=${release#v}

git rev-parse -q --verify "refs/tags/$release" >/dev/null && {
  echo "render-lock: tag $release exists; a released lock cannot be regenerated" >&2; exit 1; }
dirty=$(git status --porcelain | grep -v '^\(..\)\? versions\.lock$' || true)
[ -z "$dirty" ] || {
  echo "render-lock: working tree must be clean apart from versions.lock:" >&2; echo "$dirty" >&2; exit 1; }

tmp=$(mktemp); trap 'rm -f "$tmp"' EXIT
{
  printf '{\n  "release": "%s",\n' "$release"
  printf '  "repo": { "tag": "%s" },\n' "$release"
  printf '  "protocol": { "path": "nanoprotocol", "version": "%s" },\n' "$version"
  printf '  "services": {\n'
} > "$tmp"

first=1
for svc in "${SERVICES[@]}"; do
  image="$REGISTRY/$svc:$version"
  docker image inspect "$image" >/dev/null 2>&1 || {
    echo "render-lock: image $image is not present locally" >&2; exit 1; }
  image_digest=$(docker image inspect "$image" --format '{{range .RepoDigests}}{{println .}}{{end}}' |
    sed -n 's/.*@\(sha256:[0-9a-f]*\)$/\1/p' | head -1)
  artifact=$("$root/scripts/release/artifact-digest.sh" "$svc" "$image")
  [ $first -eq 1 ] || printf ',\n' >> "$tmp"
  first=0
  printf '    "%s": { "version": "%s", "image": "%s", "image_digest": "%s", "artifact_digest": "%s" }' \
    "$svc" "$version" "$image" "${image_digest:-}" "$artifact" >> "$tmp"
done
printf '\n  }\n}\n' >> "$tmp"
mv "$tmp" versions.lock; trap - EXIT
echo "wrote versions.lock for $release (single commit)"
