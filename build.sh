#!/bin/bash
# Build the release archive of MCAdmin from source.
#
#   ./build.sh
#
# The package is not signed. Use tools/release.sh to make a signed release.
#
# Needs only Go. The program that measures the game is in the repository compiled, see meter/build.sh.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
[ "${1:-}" != --help ] || { sed -n '2,8p' "$0"; exit 0; }
version=$(<VERSION)
name="MCAdmin-$version"
bash -n install
( cd src && go vet . && go test . )
rm -rf ./dist/stage
stage="dist/stage/$name"
mkdir -p "$stage"/{bin,web,source}
( cd src && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v2 go build -trimpath -ldflags "-s -w -X main.version=$version" -o "../$stage/bin/mcadmin" . )
cp -r src/web/static/. "$stage/web/"
cp meter/meter.jar "$stage/meter.jar"
docs=(VERSION README.md CHANGELOG.md LICENSE.md THIRD-PARTY.md)
cp -r deploy install "${docs[@]}" "$stage/"
tar -C . -cf - "${docs[@]}" build.sh install deploy meter tools src | tar -C "$stage/source" -xf -
find "$stage" -type d -exec chmod 755 {} +
find "$stage" -type f -exec chmod 644 {} +
chmod 755 "$stage"/{install,bin/mcadmin,source/install,source/build.sh,source/tools/release.sh,source/meter/build.sh}
( cd "$stage" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS && chmod 644 SHA256SUMS )
if [ -n "${MCADMIN_RELEASE_KEY:-}" ]; then
    openssl pkeyutl -sign -rawin -inkey "$MCADMIN_RELEASE_KEY" -in "$stage/SHA256SUMS" -out "$stage/SHA256SUMS.sig"
fi
tar -C dist/stage --owner=0 --group=0 --sort=name -czf "dist/$name.tar.gz" "$name"
( cd dist && sha256sum "$name.tar.gz" )
