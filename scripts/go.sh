#!/bin/sh
set -eu
script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
command -v go >/dev/null 2>&1 || { echo "Go is required. Install Go and add it to PATH." >&2; exit 1; }
# shellcheck source=scripts/macos-toolchain-env.sh
. "$script_dir/macos-toolchain-env.sh"
exec go "$@"
