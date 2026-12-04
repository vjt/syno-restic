#!/bin/sh
# Builds dist/syno-restic-<version>-<dsm arch>.spk for one Go architecture: the Go engine, the pinned restic and
# rclone (tools/fetch-bins.sh), the UI, ui/engine.json naming the version, the arch and the SHA-256 of each of the
# three binaries packed (what the page shows and checks when it installs the engine as root), and the note DSM shows
# before it uninstalls (spk/WIZARD_UIFILES). Version from VERSION.
# Usage: tools/build-spk.sh <amd64|arm64>
set -eu
goarch=${1:?usage: tools/build-spk.sh <amd64|arm64>}
cd "$(dirname "$0")/.."
case "$goarch" in
  amd64) dsmarch=x86_64 ;;
  arm64) dsmarch=armv8 ;;
  *) echo "unknown arch: $goarch" >&2; exit 1 ;;
esac
version=$(cat VERSION)
own="--owner=0 --group=0 --numeric-owner"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/pkg/bin" "$work/spk" dist

CGO_ENABLED=0 GOOS=linux GOARCH=$goarch go build -trimpath -ldflags "-s -w -X main.version=$version" \
  -o "$work/pkg/bin/syno-restic" ./cmd/syno-restic
tools/fetch-bins.sh "$goarch" "$work/pkg/bin"
cp -R ui "$work/pkg/ui"
digest() { sha256sum "$work/pkg/bin/$1" | cut -d' ' -f1; }
printf '{"version":"%s","arch":"%s","files":{"syno-restic":"%s","restic":"%s","rclone":"%s"}}\n' \
  "$version" "$dsmarch" "$(digest syno-restic)" "$(digest restic)" "$(digest rclone)" > "$work/pkg/ui/engine.json"

chmod -R u+rwX,go+rX,go-w "$work/pkg"
chmod 755 "$work/pkg/ui/api.cgi"
# shellcheck disable=SC2086
tar -C "$work/pkg" $own -czf "$work/spk/package.tgz" bin ui

sed -e "s/@VERSION@/$version/" -e "s/@ARCH@/$dsmarch/" spk/INFO.in > "$work/spk/INFO"
cp -R spk/conf spk/scripts spk/WIZARD_UIFILES "$work/spk/"
chmod 755 "$work/spk/scripts/"*
cp ui/images/icon-64.png "$work/spk/PACKAGE_ICON.PNG"
cp ui/images/icon-256.png "$work/spk/PACKAGE_ICON_256.PNG"

out="dist/syno-restic-$version-$dsmarch.spk"
# shellcheck disable=SC2086
tar -C "$work/spk" $own -cf "$out" INFO package.tgz conf scripts WIZARD_UIFILES PACKAGE_ICON.PNG \
  PACKAGE_ICON_256.PNG
echo "$out"
