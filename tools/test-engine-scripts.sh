#!/bin/sh
# The page's install and remove scripts (ui/lib/engine.js) run as root, as DSM runs them: a fake package's three
# programs installed into /volume1/@syno-restic/bin; then, with the package upgraded, a script naming a digest the
# package's file does not have and a package whose restic is a symlink both refused with exit 1 and the installed
# engine left as it was; the upgrade installed; the state dir removed.
# CI only: it writes /var/packages/syno-restic and /volume1/@syno-restic as root. Usage: tools/test-engine-scripts.sh
set -eu
pkg=/var/packages/syno-restic
src=$pkg/target/bin
root=/volume1/@syno-restic
[ "${GITHUB_ACTIONS:-}" = true ] || { echo "CI only: it writes $pkg and $root as root" >&2; exit 2; }
if [ -e "$pkg" ] || [ -L "$pkg" ] || [ -e "$root" ] || [ -L "$root" ]; then
  echo "$pkg or $root already exists" >&2
  exit 2
fi
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"; sudo rm -rf "$pkg" "$root"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}
# script <install|remove> [<engine.json>]: what engine.js writes for $root.
script() {
  node --input-type=module -e '
    import { readFileSync } from "node:fs";
    import { installScript, removeScript } from "./ui/lib/engine.js";
    const [what, engine] = process.argv.slice(1);
    const dir = "/volume1/@syno-restic";
    const install = () => installScript(JSON.parse(readFileSync(engine, "utf8")), dir);
    process.stdout.write(what === "install" ? install() : removeScript(dir));
  ' "$@"
}
# engine <syno-restic> <restic> <rclone>: $work/engine.json naming those digests.
engine() {
  printf '{"version":"0.0.0","arch":"x86_64","files":{"syno-restic":"%s","restic":"%s","rclone":"%s"}}\n' "$@" \
    > "$work/engine.json"
}
sum() { sha256sum "$1" | cut -d' ' -f1; }
# package <version>: the package's three programs, each a small script naming itself and the version.
package() {
  for f in syno-restic restic rclone; do
    sudo rm -f "$src/$f"
    printf '#!/bin/sh\necho %s %s\n' "$f" "$1" | sudo tee "$src/$f" > /dev/null
  done
  sudo chmod 755 "$src"/*
}
# as_root <name>: runs $work/<name>.sh with sudo sh, its output in $work/<name>.out; prints the exit status.
as_root() {
  rc=0
  # shellcheck disable=SC2024 # the output file is the runner's, in $work
  sudo sh "$work/$1.sh" > "$work/$1.out" 2>&1 || rc=$?
  echo "$rc"
}
# entries <dir>: every entry under <dir> with owner, group and mode.
entries() { sudo find "$1" -printf '%p %u:%g %m\n' | LC_ALL=C sort; }
# installed <dir>: entries <dir>, then the digests of the files in bin/.
installed() {
  entries "$1"
  sudo sh -c 'cd "$1/bin" && sha256sum SHA256SUMS syno-restic restic rclone' sh "$root"
}
layout="$root root:root 711
$root/bin root:root 755
$root/bin/SHA256SUMS root:root 644
$root/bin/rclone root:root 755
$root/bin/restic root:root 755
$root/bin/syno-restic root:root 755"
# installs <what>: exit 0, exactly the layout (no bin.new, no bin.old), the package's files, and a SHA256SUMS that
# checks them (what the API's status reads).
installs() {
  rc=$(as_root "$1")
  [ "$rc" = 0 ] || fail "$1: exit $rc: $(cat "$work/$1.out")"
  [ "$(entries "$root")" = "$layout" ] || fail "$1: $root holds $(entries "$root")"
  for f in syno-restic restic rclone; do
    sudo cmp -s "$src/$f" "$root/bin/$f" || fail "$1: bin/$f is not the package's"
  done
  sudo sh -c 'cd "$1/bin" && sha256sum --quiet -c SHA256SUMS' sh "$root" || fail "$1: SHA256SUMS does not check"
}

sudo mkdir -p "$src"
package 1
engine "$(sum "$src/syno-restic")" "$(sum "$src/restic")" "$(sum "$src/rclone")"
script install "$work/engine.json" > "$work/install.sh"
installs install
before=$(installed "$root")
before_bin=$(installed "$root/bin")

package 2
engine "$(sum "$src/syno-restic")" "$(printf '%064d' 0)" "$(sum "$src/rclone")"
script install "$work/engine.json" > "$work/wrong.sh"
rc=$(as_root wrong)
[ "$rc" = 1 ] || fail "a wrong restic digest: exit $rc, want 1: $(cat "$work/wrong.out")"
[ "$(installed "$root")" = "$before" ] || fail "a wrong restic digest left $(installed "$root")"

# restic a symlink to a file whose digest the script names: only the symlink test refuses it. The script stops in
# its copy loop, so bin.new may stay (the next install removes it): bin/ is what must not change.
printf '#!/bin/sh\necho another file\n' | sudo tee "$pkg/target/other" > /dev/null
sudo rm "$src/restic"
sudo ln -s ../other "$src/restic"
engine "$(sum "$src/syno-restic")" "$(sum "$pkg/target/other")" "$(sum "$src/rclone")"
script install "$work/engine.json" > "$work/symlink.sh"
rc=$(as_root symlink)
[ "$rc" = 1 ] || fail "restic a symlink: exit $rc, want 1: $(cat "$work/symlink.out")"
[ "$(installed "$root/bin")" = "$before_bin" ] || fail "restic a symlink left $(installed "$root/bin")"

package 2
engine "$(sum "$src/syno-restic")" "$(sum "$src/restic")" "$(sum "$src/rclone")"
script install "$work/engine.json" > "$work/upgrade.sh"
installs upgrade
[ "$(installed "$root")" != "$before" ] || fail "upgrade: bin/ still holds version 1"

script remove > "$work/remove.sh"
rc=$(as_root remove)
[ "$rc" = 0 ] || fail "remove: exit $rc: $(cat "$work/remove.out")"
sudo test ! -e "$root" || fail "remove: $root is still there"
echo "ok: the engine's install and remove scripts as root"
