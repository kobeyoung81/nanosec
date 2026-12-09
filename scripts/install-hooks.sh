#!/bin/sh
# Install the pre-commit hook in this repository. Run once after cloning:
#   ./scripts/install-hooks.sh
set -e

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
HOOK_SRC="$REPO_ROOT/scripts/git-hooks/pre-commit"

[ -f "$HOOK_SRC" ] || { echo "ERROR: hook script not found at $HOOK_SRC"; exit 1; }

hook_dir=$(git -C "$REPO_ROOT" rev-parse --git-path hooks)
case "$hook_dir" in
  /*) ;;
  *) hook_dir="$REPO_ROOT/$hook_dir" ;;
esac

mkdir -p "$hook_dir"
cp "$HOOK_SRC" "$hook_dir/pre-commit"
chmod +x "$hook_dir/pre-commit"
echo "Installed pre-commit hook in $hook_dir"
