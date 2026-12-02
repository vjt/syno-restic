#!/bin/sh
# Checks a built .spk: layout, INFO, and that the three binaries match INFO's arch. Exits non-zero naming each problem.
set -eu
spk=${1:?usage: tools/check-spk.sh <file.spk>}
[ -f "$spk" ] || { echo "no such file: $spk" >&2; exit 1; }
bad=0
need() { # need <where> <listing> <path>...
  where=$1 listing=$2
  shift 2
  for f; do
    printf '%s\n' "$listing" | grep -qxF "$f" || { echo "missing in $where: $f" >&2; bad=1; }
  done
}
outer=$(tar -tf "$spk" | sed 's|^\./||')
need "$spk" "$outer" INFO package.tgz conf/privilege conf/resource scripts/start-stop-status \
  scripts/postinst PACKAGE_ICON.PNG PACKAGE_ICON_256.PNG
inner=$(tar -xOf "$spk" package.tgz | tar -tzf - | sed 's|^\./||')
need package.tgz "$inner" bin/syno-restic bin/restic bin/rclone ui/index.html ui/api.cgi ui/config ui/images/icon-64.png
cgimode=$(tar -xOf "$spk" package.tgz | tar -tvzf - | awk '$NF=="ui/api.cgi" || $NF=="./ui/api.cgi" {print $1}')
case "$cgimode" in
  -rwxr-xr-x) ;;
  *) echo "ui/api.cgi is not executable (mode: ${cgimode:-none})" >&2; bad=1 ;;
esac

info=$(tar -xOf "$spk" INFO)
arch=$(printf '%s\n' "$info" | sed -n 's/^arch="\(.*\)"$/\1/p')
case "$arch" in
  x86_64) machine="x86-64" ;;
  armv8) machine="aarch64" ;;
  *) echo "INFO arch unknown: $arch" >&2; exit 1 ;;
esac
for line in 'package="syno-restic"' 'dsmuidir="ui"' 'dsmappname="com.github.vjt.syno-restic"'; do
  printf '%s\n' "$info" | grep -qxF "$line" || { echo "INFO lacks: $line" >&2; bad=1; }
done
grep -q '"run-as": "package"' <<PRIV || { echo "privilege is not run-as package" >&2; bad=1; }
$(tar -xOf "$spk" conf/privilege)
PRIV
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -xOf "$spk" package.tgz | tar -xzf - -C "$work" bin
for b in syno-restic restic rclone; do
  file -b "$work/bin/$b" | grep -q "$machine" || { echo "bin/$b is not $machine: $(file -b "$work/bin/$b")" >&2; bad=1; }
  file -b "$work/bin/$b" | grep -q "statically linked" || { echo "bin/$b is not static" >&2; bad=1; }
done
[ "$bad" -eq 0 ] && echo "ok: $spk"
exit "$bad"
