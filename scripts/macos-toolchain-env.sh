#!/bin/sh
# Sourced helper for macOS builds/tests. When DEVELOPER_DIR is unset and an
# older Xcode (< 27) is selected while Command Line Tools expose MacOSX27*.sdk,
# switch DEVELOPER_DIR to Command Line Tools so CGO/Turso links cleanly.
# Explicit DEVELOPER_DIR and Xcode 27+ selections are left untouched.
clt_dir=${CONDUIT_CLT_DIR:-/Library/Developer/CommandLineTools}
if [ "$(uname -s)" = "Darwin" ] && [ -z "${DEVELOPER_DIR:-}" ] && [ -d "$clt_dir" ]; then
    clt_real=$(CDPATH= cd -- "$clt_dir" 2>/dev/null && pwd -P || printf '%s' "$clt_dir")
    selected_dev=$(xcode-select -p 2>/dev/null || true)
    if [ -n "$selected_dev" ] && [ "$selected_dev" != "$clt_dir" ] && [ "$selected_dev" != "$clt_real" ]; then
        xcode_major=$(xcodebuild -version 2>/dev/null | awk 'NR==1 && $1=="Xcode" { split($2, v, "."); print v[1] }')
        selected_sdk=$(xcrun --show-sdk-path 2>/dev/null || true)
        resolved_sdk=$selected_sdk
        if [ -n "$selected_sdk" ] && [ -d "$selected_sdk" ]; then
            resolved_sdk=$(CDPATH= cd -- "$selected_sdk" 2>/dev/null && pwd -P || printf '%s' "$selected_sdk")
        fi
        sdk_version=$(xcrun --show-sdk-version 2>/dev/null || true)
        case "$selected_sdk:$resolved_sdk" in
            "$clt_dir"/SDKs/*:*|"$clt_real"/SDKs/*:*|*:"$clt_dir"/SDKs/*|*:"$clt_real"/SDKs/*)
                case "$xcode_major:$resolved_sdk:$sdk_version" in
                    [0-9]:*/MacOSX27*:*|1[0-9]:*/MacOSX27*:*|2[0-6]:*/MacOSX27*:*|\
                    [0-9]:*:27|1[0-9]:*:27|2[0-6]:*:27|\
                    [0-9]:*:27.*|1[0-9]:*:27.*|2[0-6]:*:27.*)
                        DEVELOPER_DIR=$clt_dir
                        export DEVELOPER_DIR
                        ;;
                esac
                ;;
        esac
    fi
fi
unset clt_dir clt_real selected_dev xcode_major selected_sdk resolved_sdk sdk_version
