#!/bin/sh
# Downloads the pinned restic and rclone for one architecture, checks them against tools/bins.sha256 (digests
# committed in this repo, copied once from each release's SHA256SUMS) and unpacks them into <outdir>.
# Usage: tools/fetch-bins.sh <amd64|arm64> <outdir>
set -eu
arch=${1:?usage: tools/fetch-bins.sh <amd64|arm64> <outdir>}
out=${2:?usage: tools/fetch-bins.sh <amd64|arm64> <outdir>}
cd "$(dirname "$0")/.."
sums=$PWD/tools/bins.sha256
restic=restic_0.20.0_linux_$arch.bz2
rclone=rclone-v1.76.0-linux-$arch.zip
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
curl -fsSL -o "$work/$restic" "https://github.com/restic/restic/releases/download/v0.20.0/$restic"
curl -fsSL -o "$work/$rclone" "https://github.com/rclone/rclone/releases/download/v1.76.0/$rclone"
(cd "$work" && grep -E " ($restic|$rclone)\$" "$sums" | sha256sum -c -)
mkdir -p "$out"
bunzip2 -c "$work/$restic" > "$out/restic"
unzip -p "$work/$rclone" "rclone-v1.76.0-linux-$arch/rclone" > "$out/rclone"
chmod 755 "$out/restic" "$out/rclone"
