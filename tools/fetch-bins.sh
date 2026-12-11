#!/bin/sh
# Downloads the pinned restic and rclone for one architecture, checks them against tools/bins.sha256 (digests
# committed in this repo, copied once from each release's SHA256SUMS) and unpacks them into <outdir>. restic is
# vjt/restic-synology's build: restic 0.20.0 with one patch that restores DSM's ACLs (README «DSM's ACLs»).
# Fails closed: every downloaded file needs exactly one line in the sums file (SUMS, default tools/bins.sha256).
# With <pins>, also writes there the package's scripts/pins (spk/scripts/bins): one line per program with its
# archive's digest, its own digest and the archive's URL, which the package downloads and checks when installed.
# Usage: tools/fetch-bins.sh <amd64|arm64> <outdir> [<pins>]
set -eu
arch=${1:?usage: tools/fetch-bins.sh <amd64|arm64> <outdir> [<pins>]}
out=${2:?usage: tools/fetch-bins.sh <amd64|arm64> <outdir> [<pins>]}
pins=${3:-}
cd "$(dirname "$0")/.."
sums=${SUMS:-$PWD/tools/bins.sha256}
restic=restic_0.20.0-syno.3_linux_$arch.bz2
rclone=rclone-v1.76.0-linux-$arch.zip
restic_url=https://github.com/vjt/restic-synology/releases/download/v0.20.0-syno.3/$restic
rclone_url=https://github.com/rclone/rclone/releases/download/v1.76.0/$rclone
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for f in "$restic" "$rclone"; do
  [ "$(grep -c " $f\$" "$sums")" = 1 ] || { echo "$sums: need exactly one line for $f" >&2; exit 1; }
done
curl -fsSL -o "$work/$restic" "$restic_url"
curl -fsSL -o "$work/$rclone" "$rclone_url"
(cd "$work" && grep -E " ($restic|$rclone)\$" "$sums" | sha256sum -c -)
mkdir -p "$out"
bunzip2 -c "$work/$restic" > "$out/restic"
unzip -p "$work/$rclone" "rclone-v1.76.0-linux-$arch/rclone" > "$out/rclone"
chmod 755 "$out/restic" "$out/rclone"
if [ -n "$pins" ]; then
  digest() { sha256sum "$1" | cut -d' ' -f1; }
  printf '%s %s %s %s\n' \
    restic "$(digest "$work/$restic")" "$(digest "$out/restic")" "$restic_url" \
    rclone "$(digest "$work/$rclone")" "$(digest "$out/rclone")" "$rclone_url" > "$pins"
fi
