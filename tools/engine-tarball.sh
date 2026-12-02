#!/bin/sh
# Packs the engine binaries of the built dist/syno-restic-<version>-<dsm arch>.spk into
# dist/syno-restic-engine_<version>_<goarch>.tar.gz (entries syno-restic, restic, rclone, mode 755) and writes
# dist/SHA256SUMS: the tarball, then one line per binary. The binaries come out of the .spk's package.tgz, so the
# tarball carries exactly the bytes the package ships. Run after tools/build-spk.sh.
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
tar -C "$work/spk" -xzf "$work/spk/package.tgz" bin
for f in syno-restic restic rclone; do
  cp "$work/spk/bin/$f" "$work/engine/$f"
  chmod 755 "$work/engine/$f"
done
tar -C "$work/engine" --owner=0 --group=0 --numeric-owner -czf "dist/$tarball" syno-restic restic rclone
(cd "$work/engine" && sha256sum syno-restic restic rclone) > "$work/files.sums"
(cd dist && sha256sum "$tarball") > dist/SHA256SUMS
cat "$work/files.sums" >> dist/SHA256SUMS
echo "dist/$tarball"
