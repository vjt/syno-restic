#!/bin/sh
# Builds dist/syno-restic-<version>-<dsm arch>.spk for one Go architecture: the Go engine, the UI, ui/engine.json
# naming the version, the arch and the SHA-256 of each of the three binaries the engine is made of (what the page
# shows and checks when it installs the engine as root), and the note DSM shows before it uninstalls
# (spk/WIZARD_UIFILES). restic and rclone are not packed: tools/fetch-bins.sh downloads the pinned ones here only to
# take their digests and write scripts/pins, from which the package's lifecycle scripts download and check them on
# the NAS (spk/scripts/bins). Version from VERSION: digits and dots, as ui/loader.js takes it.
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
printf '%s\n' "$version" | grep -qxE '[0-9]+(\.[0-9]+)*' || { echo "VERSION is not digits and dots: $version" >&2; exit 1; }
own="--owner=0 --group=0 --numeric-owner"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/pkg/bin" "$work/spk" dist

CGO_ENABLED=0 GOOS=linux GOARCH=$goarch go build -trimpath -ldflags "-s -w -X main.version=$version" \
  -o "$work/pkg/bin/syno-restic" ./cmd/syno-restic
tools/fetch-bins.sh "$goarch" "$work/bins" "$work/pins"
cp -R ui "$work/pkg/ui"
# Each release's modules under URLs of their own: DSM serves ui/ with no Cache-Control, so a browser may keep the
# previous release's modules under their plain URLs. Every relative import gets ?v=<version>, as ui/loader.js gives
# app.js and app.css; loader.js itself, the page's entry, names no version.
find "$work/pkg/ui" -name '*.js' ! -path "$work/pkg/ui/loader.js" \
  -exec sed -i -E "s#((from |import\\()\"\\.\\.?/[^\"]*\\.js)\"#\\1?v=$version\"#g" {} +
digest() { sha256sum "$1" | cut -d' ' -f1; }
printf '{"version":"%s","arch":"%s","files":{"syno-restic":"%s","restic":"%s","rclone":"%s"}}\n' \
  "$version" "$dsmarch" "$(digest "$work/pkg/bin/syno-restic")" "$(digest "$work/bins/restic")" \
  "$(digest "$work/bins/rclone")" > "$work/pkg/ui/engine.json"

chmod -R u+rwX,go+rX,go-w "$work/pkg"
chmod 755 "$work/pkg/ui/api.cgi"
# shellcheck disable=SC2086
tar -C "$work/pkg" $own -czf "$work/spk/package.tgz" bin ui

sed -e "s/@VERSION@/$version/" -e "s/@ARCH@/$dsmarch/" spk/INFO.in > "$work/spk/INFO"
cp -R spk/conf spk/scripts spk/WIZARD_UIFILES "$work/spk/"
cp "$work/pins" "$work/spk/scripts/pins"
chmod 755 "$work/spk/scripts/"*
chmod 644 "$work/spk/scripts/bins" "$work/spk/scripts/pins"
cp ui/images/icon-64.png "$work/spk/PACKAGE_ICON.PNG"
cp ui/images/icon-256.png "$work/spk/PACKAGE_ICON_256.PNG"

out="dist/syno-restic-$version-$dsmarch.spk"
# shellcheck disable=SC2086
tar -C "$work/spk" $own -cf "$out" INFO package.tgz conf scripts WIZARD_UIFILES PACKAGE_ICON.PNG \
  PACKAGE_ICON_256.PNG
echo "$out"
