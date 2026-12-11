#!/bin/sh
# Checks a built .spk: layout, INFO, that the uninstall notes are wizard files, that syno-restic matches INFO's
# arch, that restic and rclone are not packed and scripts/pins names them (archive digests as in tools/bins.sha256,
# URLs for INFO's arch, program digests as in ui/engine.json), that ui/engine.json names INFO's version and arch and
# the binaries' digests, that the page's modules load under the release's own URLs, and what the lifecycle scripts
# do, run as DSM runs them (as the package user, SYNOPKG_* naming stand-in dirs): an install downloads restic and
# rclone and places them; an upgrade with no network takes them from the installed version; with no network or a
# bad download nothing is placed and DSM gets a message; the package's var dir is made 0700.
# Downloads restic and rclone once. Exits non-zero naming each problem.
set -eu
spk=${1:?usage: tools/check-spk.sh <file.spk>}
[ -f "$spk" ] || { echo "no such file: $spk" >&2; exit 1; }
sums=$(cd "$(dirname "$0")" && pwd)/bins.sha256
bad=0
need() { # need <where> <listing> <path>...
  where=$1 listing=$2
  shift 2
  for f; do
    printf '%s\n' "$listing" | grep -qxF "$f" || { echo "missing in $where: $f" >&2; bad=1; }
  done
}
outer=$(tar -tf "$spk" | sed 's|^\./||')
need "$spk" "$outer" INFO package.tgz conf/privilege conf/resource scripts/start-stop-status scripts/preinst \
  scripts/postinst scripts/preupgrade scripts/postupgrade scripts/bins scripts/pins PACKAGE_ICON.PNG \
  PACKAGE_ICON_256.PNG WIZARD_UIFILES/uninstall_uifile WIZARD_UIFILES/uninstall_uifile_ita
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
need package.tgz "$inner" bin/syno-restic ui/index.html ui/loader.js ui/app.js ui/app.css ui/lib/ ui/views/ \
  ui/api.cgi ui/config ui/engine.json ui/images/icon-64.png
for b in restic rclone; do
  if printf '%s\n' "$inner" | grep -qxF "bin/$b"; then
    echo "package.tgz carries bin/$b: the package downloads it when installed" >&2
    bad=1
  fi
done
cgimode=$(tar -xOf "$spk" package.tgz | tar -tvzf - | awk '$NF=="ui/api.cgi" || $NF=="./ui/api.cgi" {print $1}')
case "$cgimode" in
  -rwxr-xr-x) ;;
  *) echo "ui/api.cgi is not executable (mode: ${cgimode:-none})" >&2; bad=1 ;;
esac

info=$(tar -xOf "$spk" INFO)
arch=$(printf '%s\n' "$info" | sed -n 's/^arch="\(.*\)"$/\1/p')
case "$arch" in
  x86_64) machine="x86-64" goarch=amd64 ;;
  armv8) machine="aarch64" goarch=arm64 ;;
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
mkdir "$work/target" "$work/spk"
tar -xOf "$spk" package.tgz | tar -xzf - -C "$work/target"
tar -xf "$spk" -C "$work/spk" scripts
sum() { sha256sum "$1" | cut -d' ' -f1; }
# shellcheck disable=SC2012 # a dir made here, names without spaces
list() { ls -A "$1" 2>/dev/null | tr '\n' ' '; }
binary() { # binary <file> <what>: a static executable for INFO's arch
  file -b "$1" | grep -q "$machine" || { echo "$2 is not $machine: $(file -b "$1")" >&2; bad=1; }
  file -b "$1" | grep -q "statically linked" || { echo "$2 is not static" >&2; bad=1; }
}
binary "$work/target/bin/syno-restic" bin/syno-restic
# ui/engine.json is one line, as build-spk.sh writes it: {"version":"...","arch":"...","files":{"syno-restic":"...",...}}.
engine=$(cat "$work/target/ui/engine.json" 2>/dev/null || true)
version=$(printf '%s\n' "$info" | sed -n 's/^version="\(.*\)"$/\1/p')
case "$engine" in
  "{\"version\":\"$version\",\"arch\":\"$arch\","*) ;;
  *) echo "ui/engine.json does not start with version $version and arch $arch: ${engine:-missing}" >&2; bad=1 ;;
esac
pin() { printf '%s\n' "$engine" | sed -n "s/.*\"$1\":\"\([0-9a-f]\{64\}\)\".*/\1/p"; }
got=$(sum "$work/target/bin/syno-restic")
[ "$(pin syno-restic)" = "$got" ] ||
  { echo "ui/engine.json: syno-restic is $(pin syno-restic), bin/syno-restic hashes to $got" >&2; bad=1; }

# scripts/pins: "<name> <archive digest> <program digest> <url>", one line for each of restic and rclone.
pins=$work/spk/scripts/pins
[ -f "$pins" ] || : > "$pins" # reported missing above
[ "$(grep -c . "$pins")" = 2 ] || { echo "scripts/pins: want 2 lines, has $(grep -c . "$pins")" >&2; bad=1; }
for b in restic rclone; do
  if [ "$(grep -c "^$b " "$pins")" != 1 ]; then
    echo "scripts/pins: need exactly one line for $b" >&2
    bad=1
    continue
  fi
  # shellcheck disable=SC2046 # the line's four words
  set -- $(grep "^$b " "$pins")
  url=${4:-}
  file=${url##*/}
  case $b in
    restic) repo=vjt/restic-synology ;; # restic with the DSM ACL patch (README «DSM's ACLs»)
    rclone) repo=rclone/rclone ;;
  esac
  case "$url" in
    "https://github.com/$repo/releases/download/"*"$goarch"*) ;;
    *) echo "scripts/pins: $b's URL is not a $repo release for $goarch: $url" >&2; bad=1 ;;
  esac
  if [ "$#" != 4 ] || [ "$2" != "$(grep " $file\$" "$sums" | cut -d' ' -f1)" ]; then
    echo "scripts/pins: $b's archive digest is not tools/bins.sha256's for $file" >&2
    bad=1
  fi
  [ "$3" = "$(pin "$b")" ] || { echo "scripts/pins: $b's program digest is not ui/engine.json's" >&2; bad=1; }
done

# The page's modules under the release's own URLs (DSM serves ui/ with no Cache-Control): index.html loads
# loader.js and nothing else of ui/; loader.js imports app.js?v=${version} and names no version itself (it reads it
# from engine.json); in every other module each quoted literal naming a relative .js file, whatever the syntax
# around it (build-spk.sh rewrites only `from "…"` and `import("…")`), ends in ?v=<version>.
# shellcheck disable=SC2086 # $refs and $specs: a few words, printed on one line
refs=$(grep -oE '(src|href)="[^"]*"' "$work/target/ui/index.html" | sed -E 's/^[a-z]+="(.*)"$/\1/' || true)
[ "$refs" = loader.js ] || { echo "ui/index.html loads $(echo $refs), not loader.js alone" >&2; bad=1; }
relative="[\"'\`]\\.\\.?/[^\"'\`]*\\.js(\\?[^\"'\`]*)?[\"'\`]"
# shellcheck disable=SC2086
for f in $(cd "$work/target/ui" && find . -name '*.js' | sed 's|^\./||' | sort); do
  specs=$(grep -oE "$relative" "$work/target/ui/$f" | sed 's/^.\(.*\).$/\1/' || true)
  if [ "$f" = loader.js ]; then
    # shellcheck disable=SC2016 # the loader's own template literal, as written
    if [ "$specs" != './app.js?v=${version}' ] || grep -qE '\?v=[0-9]' "$work/target/ui/$f"; then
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

# The lifecycle scripts, with stand-ins: $work/target for the package's target, $work/var for its var dir, $work/log
# for the message DSM shows. $path is their PATH: a curl that always fails stands for no network.
mkdir "$work/offline" "$work/junk"
printf '#!/bin/sh\nexit 7\n' > "$work/offline/curl"
# shellcheck disable=SC2016 # the fake's own $1 and $2
printf '#!/bin/sh\nwhile [ $# -gt 0 ]; do [ "$1" = -o ] && echo junk > "$2"; shift; done\n' > "$work/junk/curl"
chmod 755 "$work/offline/curl" "$work/junk/curl"
path=$PATH
run() { # run <script> [<arg>]
  script=$1
  shift
  : > "$work/log"
  PATH=$path SYNOPKG_PKGVAR=$work/var SYNOPKG_PKGDEST=$work/target SYNOPKG_TEMP_LOGFILE=$work/log \
    sh "$work/spk/scripts/$script" "$@" >/dev/null 2>&1
}
fresh() { # a new package tree, as DSM extracts it on an install or an upgrade
  rm -rf "${work:?}/target"
  mkdir "$work/target"
  tar -xOf "$spk" package.tgz | tar -xzf - -C "$work/target"
}
placed() { # placed <what>: target/bin holds syno-restic and the pinned restic and rclone, 755, and nothing else
  for b in restic rclone; do
    f=$work/target/bin/$b
    if [ ! -f "$f" ] || [ "$(sum "$f")" != "$(pin "$b")" ]; then
      echo "$1: bin/$b is not the pinned one" >&2
      bad=1
      continue
    fi
    # shellcheck disable=SC2012 # ls on a file made here
    [ "$(ls -l "$f" | cut -c1-10)" = -rwxr-xr-x ] || { echo "$1: bin/$b is not 755" >&2; bad=1; }
    binary "$f" "$1: bin/$b"
  done
  [ "$(list "$work/target/bin")" = "rclone restic syno-restic " ] ||
    { echo "$1: bin/ holds $(list "$work/target/bin")" >&2; bad=1; }
  [ ! -e "$work/var/bins.staged" ] || { echo "$1: var/bins.staged left behind" >&2; bad=1; }
}
nothing() { # nothing <what>: the script failed, told DSM why, and placed nothing
  [ -s "$work/log" ] || { echo "$1: no message for DSM" >&2; bad=1; }
  [ "$(list "$work/target/bin")" = "syno-restic " ] ||
    { echo "$1: bin/ holds $(list "$work/target/bin")" >&2; bad=1; }
}

# An install: preinst stages restic and rclone, postinst places them.
mkdir -m 755 "$work/var"
run preinst || { echo "install: preinst failed: $(cat "$work/log")" >&2; bad=1; }
run postinst || { echo "install: postinst failed: $(cat "$work/log")" >&2; bad=1; }
placed install

# An upgrade with no network: preupgrade stages the installed restic and rclone, DSM swaps the tree, postinst places.
path=$work/offline:$PATH
run preupgrade || { echo "upgrade: preupgrade failed: $(cat "$work/log")" >&2; bad=1; }
fresh
for script in preinst postinst postupgrade; do
  run "$script" || { echo "upgrade: $script failed: $(cat "$work/log")" >&2; bad=1; }
done
placed "upgrade with no network"

# DSM creates the package's var dir 0755: postinst, postupgrade and `start-stop-status start` make it 0700, and fail
# when SYNOPKG_PKGVAR is not set.
# shellcheck disable=SC2012,SC2086 # ls on a dir made here; $arg is empty or one word
for script in postinst postupgrade 'start-stop-status start'; do
  file=${script%% *}
  arg=${script#"$file"}
  rm -rf "${work:?}/var"
  mkdir -m 755 "$work/var"
  run "$file" $arg || { echo "scripts/$script failed" >&2; bad=1; }
  mode=$(ls -ld "$work/var" | cut -c1-10)
  [ "$mode" = drwx------ ] || { echo "scripts/$script leaves var $mode, want drwx------" >&2; bad=1; }
  if PATH=$path SYNOPKG_PKGVAR='' SYNOPKG_PKGDEST=$work/target sh "$work/spk/scripts/$file" $arg >/dev/null 2>&1; then
    echo "scripts/$script succeeds without SYNOPKG_PKGVAR" >&2
    bad=1
  fi
done

# An upgrade with no network over an installed restic that is not the pinned one: preupgrade stages nothing of it
# and fails, which stops the upgrade before DSM removes the installed version.
path=$work/offline:$PATH
echo tampered >> "$work/target/bin/restic"
if run preupgrade; then
  echo "tampered: preupgrade succeeds" >&2
  bad=1
fi
[ -s "$work/log" ] || { echo "tampered: no message for DSM" >&2; bad=1; }
[ ! -e "$work/var/bins.staged/restic" ] || { echo "tampered: preupgrade staged the installed restic" >&2; bad=1; }

# No network, or a download that is not the pinned one: the script fails, says why, and places nothing.
for net in offline junk; do
  path=$work/$net:$PATH
  case $net in
    offline) want='could not download' ;;
    junk) want='SHA-256' ;;
  esac
  for script in preinst postinst; do
    fresh
    rm -rf "${work:?}/var"
    mkdir -m 755 "$work/var"
    if run "$script"; then
      echo "$net: $script succeeds" >&2
      bad=1
    fi
    nothing "$net: $script"
    grep -q "$want" "$work/log" || { echo "$net: $script's message lacks '$want': $(cat "$work/log")" >&2; bad=1; }
    [ -z "$(list "$work/var/bins.staged")" ] ||
      { echo "$net: $script leaves var/bins.staged holding $(list "$work/var/bins.staged")" >&2; bad=1; }
  done
done
[ "$bad" -eq 0 ] && echo "ok: $spk"
exit "$bad"
