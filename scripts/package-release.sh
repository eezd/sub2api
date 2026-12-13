#!/usr/bin/env bash
# Compile and package only Linux amd64 from an already embedded frontend.
set -euo pipefail
(( $# == 1 )) || { printf 'Usage: bash %s OUTPUT_DIR\n' "$0" >&2; exit 2; }
output=$(realpath -e -- "$1")
: "${VERSION:?}" "${SOURCE_SHA:?}" "${BUILT_AT:?}"
name="sub2api_${VERSION}_linux_amd64"
package=$(mktemp -d)
mkdir "$package/$name"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C backend build -tags embed -trimpath \
    -ldflags="-s -w -X main.Version=$VERSION -X main.Commit=$SOURCE_SHA -X main.Date=$BUILT_AT -X main.BuildType=release" \
    -o "$package/$name/sub2api" ./cmd/server
cp -R LICENSE LICENSES THIRD_PARTY_NOTICES.md backend/resources "$package/$name/"
tar -czf "$output/$name.tar.gz" -C "$package" "$name"
cp "$package/$name/sub2api" "$output/sub2api-linux-amd64"
printf 'Packaged %s\n' "$name"
