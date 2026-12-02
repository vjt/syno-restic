#!/bin/sh
# Downloads the pinned restic and rclone for one architecture, checks them against tools/bins.sha256 (digests
# committed in this repo, copied once from each release's SHA256SUMS) and unpacks them into <outdir>.
# Fails closed: every downloaded file needs exactly one line in the sums file (SUMS, default tools/bins.sha256).
# Usage: tools/fetch-bins.sh <amd64|arm64> <outdir>
set -eu
arch=${1:?usage: tools/fetch-bins.sh <amd64|arm64> <outdir>}
out=${2:?usage: tools/fetch-bins.sh <amd64|arm64> <outdir>}
cd "$(dirname "$0")/.."
sums=${SUMS:-$PWD/tools/bins.sha256}
restic=restic_0.20.0_linux_$arch.bz2
rclone=rclone-v1.76.0-linux-$arch.zip
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for f in "$restic" "$rclone"; do
  [ "$(grep -c " $f\$" "$sums")" = 1 ] || { echo "$sums: need exactly one line for $f" >&2; exit 1; }
done
curl -fsSL -o "$work/$restic" "https://github.com/restic/restic/releases/download/v0.20.0/$restic"
curl -fsSL -o "$work/$rclone" "https://github.com/rclone/rclone/releases/download/v1.76.0/$rclone"
(cd "$work" && grep -E " ($restic|$rclone)\$" "$sums" | sha256sum -c -)
mkdir -p "$out"
bunzip2 -c "$work/$restic" > "$out/restic"
unzip -p "$work/$rclone" "rclone-v1.76.0-linux-$arch/rclone" > "$out/rclone"
chmod 755 "$out/restic" "$out/rclone"
