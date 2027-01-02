#!/usr/bin/env bash
# Runs the Wails CLI at the version go.mod requires, so local builds, CI and
# releases use the same tool. go.mod is the only place that version is written.
#
#   bash scripts/wails.sh dev
#   VERSION=v1.2.3 bash scripts/wails.sh build -clean -m
#
# With VERSION set to a release tag, "build" also stamps that version into the
# app's file details (Info.plist on macOS, version resource on Windows).
set -euo pipefail

cd "$(dirname "$0")/.."

wails_version="$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v2)"

# The oldest macOS that the Go version in go.mod supports. Wails asks the C
# compiler for 10.13 unless the flags already name a version. Keep in step with
# LSMinimumSystemVersion in build/darwin.
macos_min="12.0"
if [ "$(uname -s)" = "Darwin" ]; then
    export CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -mmacosx-version-min=${macos_min}"
    export CGO_LDFLAGS="${CGO_LDFLAGS:--O2 -g} -mmacosx-version-min=${macos_min}"
fi

version="${VERSION:-dev}"
original=""
trap 'if [ -n "$original" ]; then cp "$original" wails.json; rm -f "$original"; fi' EXIT

if [ "${1:-}" = "build" ] && [ "$version" != "dev" ]; then
    # File details only take numbers, so a suffix such as -rc.1 is dropped.
    if ! [[ "$version" =~ ^v?([0-9]+\.[0-9]+\.[0-9]+)([-+][0-9A-Za-z.+-]+)?$ ]]; then
        echo "VERSION must look like v1.2.3, got: $version" >&2
        exit 1
    fi
    product_version="${BASH_REMATCH[1]}"

    # Stamp wails.json for this build only and put it back afterwards.
    original="$(mktemp)"
    cp wails.json "$original"
    sed -e "s/\"productVersion\": *\"[^\"]*\"/\"productVersion\": \"${product_version}\"/" "$original" > wails.json
    if ! grep -q "\"productVersion\": \"${product_version}\"" wails.json; then
        echo "wails.json has no info.productVersion to stamp" >&2
        exit 1
    fi
    echo "Building CullSnap ${product_version} with Wails ${wails_version}"
fi

# A Windows build carries the `cullsnap` console program inside it, so that is
# built first, with the same version. It stays afterwards for the check of the
# build to compare with; the next build replaces it.
if [ "${1:-}" = "build" ]; then
    target=""
    previous=""
    for argument in "$@"; do
        if [ "$previous" = "-platform" ]; then
            target="$argument"
        fi
        previous="$argument"
    done
    # Without -platform, Wails builds for this computer.
    if [ -z "$target" ]; then
        case "$(uname -s)" in
            MINGW* | MSYS* | CYGWIN*) target="windows/$(go env GOARCH)" ;;
        esac
    fi
    if [[ "$target" == windows* ]]; then
        arch="amd64"
        if [[ "$target" == */* ]]; then
            arch="${target#*/}"
        fi
        GOOS=windows GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${version}" \
            -o internal/connect/install/pipe/cullsnap.exe ./tools/cullsnap-pipe
    fi
fi

# On Linux, Wails builds against WebKitGTK 4.0 unless told otherwise, and with that
# the content security policy of the app's page does not reach the page. Release
# builds name the tag themselves. Here it is added wherever 4.1 is installed, unless
# tags were given.
if { [ "${1:-}" = "build" ] || [ "${1:-}" = "dev" ]; } && [ "$(uname -s)" = "Linux" ] &&
    [[ " $* " != *" -tags"* ]] && pkg-config --exists webkit2gtk-4.1 2>/dev/null; then
    set -- "$@" -tags webkit2_41
fi

go run "github.com/wailsapp/wails/v2/cmd/wails@${wails_version}" "$@"
