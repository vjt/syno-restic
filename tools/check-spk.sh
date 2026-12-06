#!/bin/sh
# Checks a built .spk: layout, INFO, that the three binaries match INFO's arch, that ui/engine.json names INFO's
# version and arch and the binaries' digests, that the page's modules load under the release's own URLs, that the
# uninstall notes are wizard files, and that the lifecycle scripts make the package's var dir 0700. Exits non-zero
# naming each problem.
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
  scripts/postinst PACKAGE_ICON.PNG PACKAGE_ICON_256.PNG \
  WIZARD_UIFILES/uninstall_uifile WIZARD_UIFILES/uninstall_uifile_ita
# What DSM shows before it uninstalls, in English and in Italian: Synology's wizard file, a JSON array of steps, each
# with a title and items that each carry a text. jq -e exits 1 (false), 4 (no input) or 5 (not JSON, or a value of
# the wrong type) for a file that is not one; any other status is jq's own failure, and its message shows.
uifile='type == "array" and length > 0 and all(.[]; (.step_title | type == "string")
  and (.items | type == "array" and length > 0) and all(.items[]; .desc | type == "string"))'
if ! command -v jq >/dev/null 2>&1; then
  echo "jq not found: it is needed to check WIZARD_UIFILES" >&2
  bad=1
else
  for f in uninstall_uifile uninstall_uifile_ita; do
    printf '%s\n' "$outer" | grep -qxF "WIZARD_UIFILES/$f" || continue # reported missing above
    rc=0
    tar -xOf "$spk" "WIZARD_UIFILES/$f" | jq -e "$uifile" >/dev/null || rc=$?
    case $rc in
      0) ;;
      1 | 4 | 5)
        echo "WIZARD_UIFILES/$f is not a wizard file: a JSON array of steps with step_title and items" >&2
        bad=1
        ;;
      *)
        echo "jq failed on WIZARD_UIFILES/$f (exit $rc)" >&2
        bad=1
        ;;
    esac
  done
fi
inner=$(tar -xOf "$spk" package.tgz | tar -tzf - | sed 's|^\./||')
need package.tgz "$inner" bin/syno-restic bin/restic bin/rclone ui/index.html ui/loader.js ui/app.js ui/app.css \
  ui/lib/ ui/views/ ui/api.cgi ui/config ui/engine.json ui/images/icon-64.png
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
tar -xOf "$spk" package.tgz | tar -xzf - -C "$work"
for b in syno-restic restic rclone; do
  file -b "$work/bin/$b" | grep -q "$machine" || { echo "bin/$b is not $machine: $(file -b "$work/bin/$b")" >&2; bad=1; }
  file -b "$work/bin/$b" | grep -q "statically linked" || { echo "bin/$b is not static" >&2; bad=1; }
done
# ui/engine.json is one line, as build-spk.sh writes it: {"version":"...","arch":"...","files":{"syno-restic":"...",...}}.
engine=$(cat "$work/ui/engine.json" 2>/dev/null || true)
version=$(printf '%s\n' "$info" | sed -n 's/^version="\(.*\)"$/\1/p')
case "$engine" in
  "{\"version\":\"$version\",\"arch\":\"$arch\","*) ;;
  *) echo "ui/engine.json does not start with version $version and arch $arch: ${engine:-missing}" >&2; bad=1 ;;
esac
for b in syno-restic restic rclone; do
  want=$(printf '%s\n' "$engine" | sed -n "s/.*\"$b\":\"\([0-9a-f]\{64\}\)\".*/\1/p")
  got=$(sha256sum "$work/bin/$b" | cut -d' ' -f1)
  [ "$want" = "$got" ] || { echo "ui/engine.json: $b is ${want:-missing}, bin/$b hashes to $got" >&2; bad=1; }
done
# The page's modules under the release's own URLs (DSM serves ui/ with no Cache-Control): index.html loads
# loader.js and nothing else of ui/; loader.js imports app.js?v=${version} and names no version itself (it reads it
# from engine.json); in every other module each quoted literal naming a relative .js file, whatever the syntax
# around it (build-spk.sh rewrites only `from "…"` and `import("…")`), ends in ?v=<version>.
# shellcheck disable=SC2086 # $refs and $specs: a few words, printed on one line
refs=$(grep -oE '(src|href)="[^"]*"' "$work/ui/index.html" | sed -E 's/^[a-z]+="(.*)"$/\1/' || true)
[ "$refs" = loader.js ] || { echo "ui/index.html loads $(echo $refs), not loader.js alone" >&2; bad=1; }
relative="[\"'\`]\\.\\.?/[^\"'\`]*\\.js(\\?[^\"'\`]*)?[\"'\`]"
# shellcheck disable=SC2086
for f in $(cd "$work/ui" && find . -name '*.js' | sed 's|^\./||' | sort); do
  specs=$(grep -oE "$relative" "$work/ui/$f" | sed 's/^.\(.*\).$/\1/' || true)
  if [ "$f" = loader.js ]; then
    # shellcheck disable=SC2016 # the loader's own template literal, as written
    if [ "$specs" != './app.js?v=${version}' ] || grep -qE '\?v=[0-9]' "$work/ui/$f"; then
      echo "ui/loader.js names a version, or imports other than app.js?v=\${version}: $(echo $specs)" >&2
      bad=1
    fi
    continue
  fi
  for s in $specs; do
    case "$s" in
      *.js"?v=$version") ;;
      *) echo "ui/$f: import \"$s\" lacks ?v=$version" >&2; bad=1 ;;
    esac
  done
done
# DSM creates the package's var dir 0755: postinst, postupgrade and `start-stop-status start` make it 0700, run on a
# stand-in dir as DSM runs them (as the package user, SYNOPKG_PKGVAR naming the dir), and fail when it is not set.
# shellcheck disable=SC2012,SC2086 # ls on a dir made here; $arg is empty or one word
for script in postinst postupgrade 'start-stop-status start'; do
  file=${script%% *}
  arg=${script#"$file"}
  tar -xOf "$spk" "scripts/$file" > "$work/script"
  mkdir -m 755 "$work/var"
  SYNOPKG_PKGVAR="$work/var" sh "$work/script" $arg >/dev/null 2>&1 || { echo "scripts/$script failed" >&2; bad=1; }
  mode=$(ls -ld "$work/var" | cut -c1-10)
  [ "$mode" = drwx------ ] || { echo "scripts/$script leaves var $mode, want drwx------" >&2; bad=1; }
  rmdir "$work/var"
  if SYNOPKG_PKGVAR='' sh "$work/script" $arg >/dev/null 2>&1; then
    echo "scripts/$script succeeds without SYNOPKG_PKGVAR" >&2
    bad=1
  fi
done
[ "$bad" -eq 0 ] && echo "ok: $spk"
exit "$bad"
