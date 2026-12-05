#!/bin/sh
# Packs the engine of the built dist/syno-restic-<version>-<dsm arch>.spk into
# dist/syno-restic-engine_<version>_<goarch>.tar.gz (entries syno-restic, restic, rclone, mode 755) and writes
# dist/SHA256SUMS: the tarball, then one line per binary. syno-restic comes out of the .spk's package.tgz; restic and
# rclone, which the package downloads when it is installed, are fetched with tools/fetch-bins.sh. Each of the three
# must hash to the digest of the .spk's ui/engine.json, so the tarball carries exactly the programs the package
# installs. For releases: CI runs it on tags only. Run after tools/build-spk.sh.
# Usage: tools/engine-tarball.sh <amd64|arm64>
set -eu
goarch=${1:?usage: tools/engine-tarball.sh <amd64|arm64>}
cd "$(dirname "$0")/.."
case "$goarch" in
  amd64) dsmarch=x86_64 ;;
  arm64) dsmarch=armv8 ;;
  *) echo "unknown arch: $goarch" >&2; exit 1 ;;
esac
version=$(cat VERSION)
spk=dist/syno-restic-$version-$dsmarch.spk
tarball=syno-restic-engine_${version}_$goarch.tar.gz
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/spk" "$work/engine"
tar -C "$work/spk" -xf "$spk" package.tgz
tar -C "$work/spk" -xzf "$work/spk/package.tgz" bin/syno-restic ui/engine.json
cp "$work/spk/bin/syno-restic" "$work/engine/syno-restic"
tools/fetch-bins.sh "$goarch" "$work/engine"
engine=$(cat "$work/spk/ui/engine.json")
for f in syno-restic restic rclone; do
  want=$(printf '%s\n' "$engine" | sed -n "s/.*\"$f\":\"\([0-9a-f]\{64\}\)\".*/\1/p")
  got=$(sha256sum "$work/engine/$f" | cut -d' ' -f1)
  [ "$want" = "$got" ] || { echo "$f hashes to $got, the package's ui/engine.json says ${want:-nothing}" >&2; exit 1; }
  chmod 755 "$work/engine/$f"
done
tar -C "$work/engine" --owner=0 --group=0 --numeric-owner -czf "dist/$tarball" syno-restic restic rclone
(cd "$work/engine" && sha256sum syno-restic restic rclone) > "$work/files.sums"
(cd dist && sha256sum "$tarball") > dist/SHA256SUMS
cat "$work/files.sums" >> dist/SHA256SUMS
echo "dist/$tarball"
