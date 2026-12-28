#!/bin/sh
# Build the React interface into views/dist when its source is newer than the last build.
# Pass --force to build it every time.
set -eu
fail() { echo "$*" >&2; exit 1; }
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
built="$repo_dir/internal/presentation/gui/views/dist/index.html"
cd "$repo_dir/internal/presentation/gui/frontend"

if [ "${1:-}" != "--force" ] && [ -f "$built" ]; then
    # Folders count too, so a deleted or renamed file also starts a build.
    changed=$(find src public index.html package.json pnpm-lock.yaml pnpm-workspace.yaml \
        tsconfig.json vite.config.ts -newer "$built" ! -name .DS_Store)
    [ -n "$changed" ] || exit 0
fi

command -v pnpm >/dev/null 2>&1 || fail "Node.js and pnpm are required to build the interface. See https://pnpm.io/installation."
echo "Building the interface..." >&2
pnpm install --frozen-lockfile >&2
pnpm build >&2
