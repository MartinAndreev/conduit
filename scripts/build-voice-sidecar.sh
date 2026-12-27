#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SIDECAR_DIR="${ROOT_DIR}/sidecar/voice"
OUT_BIN="${1:-${HOME}/.conduit/voice/bin/conduit-voice-sidecar}"
if [[ "$(uname -s)" == MINGW* || "$(uname -s)" == CYGWIN* || "$(uname -s)" == MSYS* ]]; then
  [[ "${OUT_BIN}" == *.exe ]] || OUT_BIN="${OUT_BIN}.exe"
fi

mkdir -p "$(dirname "${OUT_BIN}")"

TAGS=""
if [[ "${CONDUIT_VOICE_MALGO:-1}" == "1" ]]; then
  echo "Enabling malgo (miniaudio) local mic/playback support..."
  (cd "${SIDECAR_DIR}" && go get github.com/gen2brain/malgo@latest && go mod tidy)
  TAGS="-tags malgo"
fi

echo "Building conduit-voice-sidecar -> ${OUT_BIN}"
(cd "${SIDECAR_DIR}" && go build ${TAGS} -ldflags "-s -w" -o "${OUT_BIN}" ./cmd/conduit-voice-sidecar)
echo "Built ${OUT_BIN}"
