#!/bin/sh
# fetch-bins.sh must fail closed: a sums file that lacks a line for a downloaded file (or repeats one) is an
# error, never a silent skip. Usage: tools/test-fetch-bins.sh
set -eu
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

grep -v rclone tools/bins.sha256 > "$work/no-rclone.sums"
if SUMS=$work/no-rclone.sums tools/fetch-bins.sh amd64 "$work/out1"; then
  echo "FAIL: fetch-bins.sh accepted a sums file without the rclone line" >&2
  exit 1
fi

{ cat tools/bins.sha256; grep -F restic_0.20.0-syno.3_linux_amd64 tools/bins.sha256; } > "$work/dup.sums"
if SUMS=$work/dup.sums tools/fetch-bins.sh amd64 "$work/out2"; then
  echo "FAIL: fetch-bins.sh accepted a sums file with a duplicate restic line" >&2
  exit 1
fi

SUMS=$PWD/tools/bins.sha256 tools/fetch-bins.sh amd64 "$work/out3"
test -x "$work/out3/restic" && test -x "$work/out3/rclone"
echo "ok: fetch-bins.sh fails closed"
