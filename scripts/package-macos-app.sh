#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${CONDUIT_VERSION:-0.0.0-dev}"
ARCH="${CONDUIT_ARCH:-$(uname -m)}"
SIGN_IDENTITY="${APPLE_SIGN_IDENTITY:--}"
CREATE_DMG="false"
FRONTEND_MODE="if-changed"
OUT_DIR="${ROOT_DIR}/bin"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      VERSION="${2#v}"
      shift 2
      ;;
    --arch)
      ARCH="$2"
      shift 2
      ;;
    --sign-identity)
      SIGN_IDENTITY="$2"
      shift 2
      ;;
    --out-dir)
      OUT_DIR="$2"
      shift 2
      ;;
    --dmg)
      CREATE_DMG="true"
      shift
      ;;
    --build-frontend)
      FRONTEND_MODE="always"
      shift
      ;;
    --prebuilt-frontend)
      FRONTEND_MODE="prebuilt"
      shift
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 2
      ;;
  esac
done

case "${ARCH}" in
  arm64|aarch64) GOARCH_VAL="arm64"; ARCH_LABEL="arm64" ;;
  amd64|x86_64)  GOARCH_VAL="amd64"; ARCH_LABEL="amd64" ;;
  *)
    echo "Unsupported macOS arch: ${ARCH}" >&2
    exit 2
    ;;
esac

case "${FRONTEND_MODE}" in
  if-changed) "${ROOT_DIR}/scripts/build-frontend.sh" ;;
  always)     "${ROOT_DIR}/scripts/build-frontend.sh" --force ;;
  prebuilt)
    if [[ ! -f "${ROOT_DIR}/internal/presentation/gui/views/dist/index.html" ]]; then
      echo "--prebuilt-frontend: internal/presentation/gui/views/dist has no index.html" >&2
      exit 1
    fi
    ;;
esac

# A build without a version is another app for macOS, so it does not open in place of the installed one.
APP_NAME="Conduit"
BUNDLE_ID="io.conduit.desktop"
if [[ "${VERSION}" == 0.0.0-dev* ]]; then
  APP_NAME="Conduit Dev"
  BUNDLE_ID="io.conduit.desktop.dev"
  # Development builds had the name of the installed app before.
  OLD_APP="${OUT_DIR}/Conduit.app"
  OLD_VERSION="$(/usr/libexec/PlistBuddy -c 'Print CFBundleShortVersionString' "${OLD_APP}/Contents/Info.plist" 2>/dev/null || true)"
  if [[ "${OLD_VERSION}" == 0.0.0-dev* ]]; then
    rm -rf "${OLD_APP}"
  fi
fi
APP_DIR="${OUT_DIR}/${APP_NAME}.app"
CONTENTS_DIR="${APP_DIR}/Contents"
MACOS_DIR="${CONTENTS_DIR}/MacOS"
RESOURCES_DIR="${CONTENTS_DIR}/Resources"
ICON_PNG="${ROOT_DIR}/cmd/conduit-gui/icon.png"

rm -rf "${APP_DIR}"
mkdir -p "${MACOS_DIR}" "${RESOURCES_DIR}/bin"

LDFLAGS="-s -w -X github.com/MartinAndreev/conduit/internal/buildinfo.version=${VERSION}"
echo "Building Conduit Desktop GUI & Daemon (darwin/${GOARCH_VAL}, v${VERSION})..."
(
  cd "${ROOT_DIR}"
  GOARCH="${GOARCH_VAL}" go build -tags "desktop,production" -ldflags "${LDFLAGS}" -o "${MACOS_DIR}/Conduit" ./cmd/conduit-gui
  GOARCH="${GOARCH_VAL}" go build -ldflags "${LDFLAGS}" -o "${RESOURCES_DIR}/bin/conduit" ./cmd/conduit
)
cp "${MACOS_DIR}/Conduit" "${OUT_DIR}/conduit-gui"
cp "${RESOURCES_DIR}/bin/conduit" "${OUT_DIR}/conduit"

cp "${ROOT_DIR}/LICENSE.md" "${RESOURCES_DIR}/LICENSE.md"
if [[ -f "${ROOT_DIR}/THIRD_PARTY_NOTICES.txt" ]]; then
  cp "${ROOT_DIR}/THIRD_PARTY_NOTICES.txt" "${RESOURCES_DIR}/THIRD_PARTY_NOTICES.txt"
else
  echo "Warning: no THIRD_PARTY_NOTICES.txt. Run scripts/third-party-notices.mjs before you share this build." >&2
fi

# Generate AppIcon.icns from icon.png when macOS sips + iconutil are available
if [[ -f "${ICON_PNG}" ]] && command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
  ICONSET_DIR="$(mktemp -d)/AppIcon.iconset"
  mkdir -p "${ICONSET_DIR}"
  for sz in 16 32 128 256 512; do
    sips -z "${sz}" "${sz}" "${ICON_PNG}" --out "${ICONSET_DIR}/icon_${sz}x${sz}.png" >/dev/null 2>&1 || true
    dbl=$((sz * 2))
    sips -z "${dbl}" "${dbl}" "${ICON_PNG}" --out "${ICONSET_DIR}/icon_${sz}x${sz}@2x.png" >/dev/null 2>&1 || true
  done
  iconutil -c icns "${ICONSET_DIR}" -o "${RESOURCES_DIR}/AppIcon.icns" >/dev/null 2>&1 || true
  rm -rf "$(dirname "${ICONSET_DIR}")"
fi

cat > "${CONTENTS_DIR}/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleDisplayName</key>
  <string>${APP_NAME}</string>
  <key>CFBundleExecutable</key>
  <string>Conduit</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundleIdentifier</key>
  <string>${BUNDLE_ID}</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>${APP_NAME}</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>LSMinimumSystemVersion</key>
  <string>13.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSMicrophoneUsageDescription</key>
  <string>Conduit uses your microphone when Experimental Voice Mode dictation is enabled.</string>
</dict>
</plist>
PLIST

# Sign the bundle (Developer ID with hardened runtime if provided, otherwise ad-hoc "-")
if command -v codesign >/dev/null 2>&1; then
  if [[ "${SIGN_IDENTITY}" == "-" ]]; then
    codesign --force --deep --sign - "${APP_DIR}"
  else
    codesign --force --deep --options runtime --timestamp --sign "${SIGN_IDENTITY}" "${APP_DIR}"
  fi
fi

echo "Packaged ${APP_DIR}"

if [[ "${CREATE_DMG}" == "true" ]] && command -v hdiutil >/dev/null 2>&1; then
  DMG_PATH="${OUT_DIR}/Conduit-${VERSION}-darwin-${ARCH_LABEL}.dmg"
  ZIP_PATH="${OUT_DIR}/Conduit-${VERSION}-darwin-${ARCH_LABEL}.zip"
  STAGE_DIR="$(mktemp -d)"
  cp -R "${APP_DIR}" "${STAGE_DIR}/${APP_NAME}.app"
  ln -s /Applications "${STAGE_DIR}/Applications"
  # The Finder window: background, size and icon places. See scripts/dmg/README.md.
  mkdir "${STAGE_DIR}/.background"
  cp "${ROOT_DIR}/scripts/dmg/background.tiff" "${STAGE_DIR}/.background/background.tiff"
  cp "${ROOT_DIR}/scripts/dmg/DS_Store" "${STAGE_DIR}/.DS_Store"
  rm -f "${DMG_PATH}" "${ZIP_PATH}"
  hdiutil create -volname "Conduit" -srcfolder "${STAGE_DIR}" -ov -format UDZO "${DMG_PATH}" >/dev/null
  (cd "${STAGE_DIR}" && ditto -c -k --sequesterRsrc --keepParent "${APP_NAME}.app" "${ZIP_PATH}")
  rm -rf "${STAGE_DIR}"
  echo "Created ${DMG_PATH}"
  echo "Created ${ZIP_PATH}"
fi
