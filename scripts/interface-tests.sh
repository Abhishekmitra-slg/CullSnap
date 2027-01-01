#!/usr/bin/env bash
# Picture, accessibility, idle and old web engine tests of the interface, in the
# same containers here and in CI, so that fonts and pixels agree. Needs Docker.
#
#   scripts/interface-tests.sh            run the tests
#   scripts/interface-tests.sh --update   renew frontend/screenshots and the known faults
#
# INTERFACE_DOCKER_ARGS adds arguments to the containers that need the network,
# for example to pass a proxy.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
# The version has to be the one of @playwright/test in frontend/package.json.
image=mcr.microsoft.com/playwright:v1.66.1-noble@sha256:6e51ecafc37cbc4a35e851b5610767561f89e7f0de7d2e91032b74a24f854199
# Playwright 1.15.2 has WebKit 15.0, and 1.22.0 has WebKit 15.4.
old_engines=(
    1.15.2=mcr.microsoft.com/playwright@sha256:d6d6919fe9878ad080e8b525029c0dacf8dc000732de35a604875d5aa790f6ac
    1.22.0=mcr.microsoft.com/playwright@sha256:4acad6159e3b6e790b11d7c62af7008d843f2d9f687868e40e65a2871d797b38
)

update=()
if [[ ${1:-} == --update ]]; then
    update=(--update-snapshots=changed)
elif [[ $# -gt 0 ]]; then
    echo "usage: $0 [--update]" >&2
    exit 2
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
read -r -a extra <<<"${INTERFACE_DOCKER_ARGS:-}"

# Copy the frontend, so that the container never touches the node_modules here.
mkdir "$work/app" "$work/home"
tar -C "$root/frontend" --exclude=./node_modules --exclude='./dist*' --exclude=./test-results -cf - . |
    tar -C "$work/app" -xf -
cp -R "$root/scripts/interface-tests" "$work/engines"

docker run --rm --init --ipc=host --user "$(id -u):$(id -g)" -e HOME=/work/home -e CI \
    ${extra[@]+"${extra[@]}"} -v "$work:/work" -w /work/app "$image" bash -euo pipefail -c '
        npm ci --no-audit --no-fund
        npm run build
        npx --no-install tsc -p interface
        npm run build:gallery
        if [[ -n $(find dist -name "*gallery*") ]] || grep -rq "gallery: no answer" dist; then
            echo "the gallery ended up in the app" >&2
            exit 1
        fi
        for engine in /work/engines/engine-*; do
            cp "$engine/manifest.json" "$engine/package.json"
            cp "$engine/lock.json" "$engine/package-lock.json"
            npm ci --prefix "$engine" --ignore-scripts --no-audit --no-fund
        done
    '

status=0
docker run --rm --init --ipc=host --network none --user "$(id -u):$(id -g)" -e HOME=/work/home -e CI \
    -v "$work:/work" -w /work/app "$image" \
    npx --no-install playwright test -c interface pictures -g "looks as pictured, dark" --repeat-each=14 || status=$?

for entry in "${old_engines[@]}"; do
    docker run --rm --init --ipc=host --network none -v "$work:/work:ro" "${entry#*=}" \
        node /work/app/interface/old-engine.cjs \
        "/work/engines/engine-${entry%%=*}/node_modules/playwright-core" /work/app/dist /work/app/dist-gallery || status=1
done

rm -rf "$root/frontend/test-results"
if [[ -d $work/app/test-results ]]; then
    cp -R "$work/app/test-results" "$root/frontend/test-results"
fi
if [[ ${#update[@]} -gt 0 ]]; then
    rm -rf "$root/frontend/screenshots"
    cp -R "$work/app/screenshots" "$root/frontend/screenshots"
    cp "$work/app/interface/axe-known.json" "$root/frontend/interface/axe-known.json"
fi
exit "$status"
