#!/bin/sh
# Tests tools/check-spk.sh on a built .spk: the package passes; a wizard file that is not one fails as such, and only
# that one; a module import left without the release's ?v= fails, naming that import only, whatever its form (a
# side-effect import in single quotes, which build-spk.sh's rewrite does not handle); without jq, or with a jq that
# fails, the check says so instead of blaming the wizard files.
# Usage: tools/test-check-spk.sh <file.spk>
set -eu
spk=${1:?usage: tools/test-check-spk.sh <file.spk>}
checker=$(cd "$(dirname "$0")" && pwd)/check-spk.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
bad=0

# check <spk> <PATH>: runs check-spk.sh with that PATH; its output (stdout and stderr) in $work/out, its status in $rc.
check() {
  rc=0
  PATH=$2 "$checker" "$1" >"$work/out" 2>&1 || rc=$?
}
fail() {
  echo "FAIL: $*" >&2
  sed 's/^/  | /' "$work/out" >&2
  bad=1
}
says() { grep -qF -- "$1" "$work/out"; }

check "$spk" "$PATH"
[ "$rc" -eq 0 ] && says "ok: $spk" || fail "the package as built does not pass"

# The package with uninstall_uifile that is not JSON.
mkdir "$work/spk"
tar -xf "$spk" -C "$work/spk"
printf 'not json\n' >"$work/spk/WIZARD_UIFILES/uninstall_uifile"
# shellcheck disable=SC2046 # the package's top-level names, none with a space
tar -C "$work/spk" -cf "$work/broken.spk" $(ls "$work/spk")
check "$work/broken.spk" "$PATH"
{ [ "$rc" -ne 0 ] && says "WIZARD_UIFILES/uninstall_uifile is not a wizard file" &&
  ! says "WIZARD_UIFILES/uninstall_uifile_ita is not"; } || fail "a uninstall_uifile that is not JSON"

# The package with one module import as in the source tree, without ?v=: ui/lib/dom.js's import of ./api.js.
mkdir -p "$work/plain/pkg"
tar -xf "$spk" -C "$work/plain"
tar -xzf "$work/plain/package.tgz" -C "$work/plain/pkg"
sed -i 's#"\./api\.js?v=[^"]*"#"./api.js"#' "$work/plain/pkg/ui/lib/dom.js"
grep -qF 'from "./api.js";' "$work/plain/pkg/ui/lib/dom.js" || fail "ui/lib/dom.js does not import ./api.js"
tar -C "$work/plain/pkg" -czf "$work/plain/package.tgz" bin ui
rm -rf "$work/plain/pkg"
# shellcheck disable=SC2046 # the package's top-level names, none with a space
tar -C "$work/plain" -cf "$work/plain.spk" $(ls "$work/plain")
check "$work/plain.spk" "$PATH"
{ [ "$rc" -ne 0 ] && says 'ui/lib/dom.js: import "./api.js" lacks ?v=' && [ "$(grep -c 'lacks ?v=' "$work/out")" -eq 1 ]; } ||
  fail "a module import without ?v="

# The package with a side-effect import in single quotes added to ui/lib/dom.js, as the rewrite would leave it.
mkdir -p "$work/side/pkg"
tar -xf "$spk" -C "$work/side"
tar -xzf "$work/side/package.tgz" -C "$work/side/pkg"
printf "import './x.js';\n" >>"$work/side/pkg/ui/lib/dom.js"
tar -C "$work/side/pkg" -czf "$work/side/package.tgz" bin ui
rm -rf "$work/side/pkg"
# shellcheck disable=SC2046 # the package's top-level names, none with a space
tar -C "$work/side" -cf "$work/side.spk" $(ls "$work/side")
check "$work/side.spk" "$PATH"
{ [ "$rc" -ne 0 ] && says 'ui/lib/dom.js: import "./x.js" lacks ?v=' && [ "$(grep -c 'lacks ?v=' "$work/out")" -eq 1 ]; } ||
  fail "a side-effect import without ?v="

# A PATH with every program but jq.
mkdir "$work/nojq"
for dir in /usr/local/sbin /usr/local/bin /usr/sbin /usr/bin /sbin /bin; do
  [ -d "$dir" ] || continue
  for prog in "$dir"/*; do
    name=${prog##*/}
    # -L, not -e: a link to a dangling link (the runner has some) is there all the same; the first directory wins.
    [ "$name" = jq ] || [ -L "$work/nojq/$name" ] || ln -s "$prog" "$work/nojq/$name"
  done
done
if (PATH=$work/nojq && command -v jq >/dev/null 2>&1); then
  echo "FAIL: jq is still on the PATH made without it" >&2
  bad=1
fi
check "$spk" "$work/nojq"
{ [ "$rc" -ne 0 ] && says "jq not found" && ! says "not a wizard file"; } || fail "check-spk without jq"

# A jq that fails whatever its input, as a jq too old for the filter would.
mkdir "$work/badjq"
printf '#!/bin/sh\necho "jq: error: compile error" >&2\nexit 3\n' >"$work/badjq/jq"
chmod 755 "$work/badjq/jq"
check "$spk" "$work/badjq:$PATH"
{ [ "$rc" -ne 0 ] && says "jq failed on WIZARD_UIFILES/uninstall_uifile" && ! says "not a wizard file"; } ||
  fail "check-spk with a jq that fails"

[ "$bad" -eq 0 ] && echo "ok: check-spk.sh on $spk"
exit "$bad"
