#!/bin/sh
# Push the current branch and wait for its CI run on this exact commit; exit with the run's result.
# The test suite runs in GitHub Actions only (the dev machine is an ARM board).
set -eu
sha=$(git rev-parse HEAD)
branch=$(git rev-parse --abbrev-ref HEAD)
git push -q origin "$branch:refs/heads/$branch"
repo=$(gh repo view --json nameWithOwner -q .nameWithOwner)
id=""
for _ in $(seq 200); do
  id=$(gh api "repos/$repo/actions/runs?per_page=30" -q ".workflow_runs[] | select(.head_sha == \"$sha\" and .name == \"ci\") | .id" 2>/dev/null | head -1 || true)
  [ -n "$id" ] && break
  sleep 3
done
[ -n "$id" ] || { echo "no CI run for $sha" >&2; exit 2; }
gh run watch -R "$repo" "$id" --exit-status >/dev/null 2>&1 && rc=0 || rc=$?
gh run view -R "$repo" "$id" --log 2>/dev/null | sed -n 's/^[^\t]*\t[^\t]*\t[0-9TZ:.-]* //p' | grep -E "^(--- FAIL|FAIL|ok  |PASS|panic:|    [a-z_]+\.go:[0-9]+:|not ok|# (pass|fail) )" | head -40
echo "ci run $id on $sha: $([ $rc -eq 0 ] && echo PASS || echo FAIL)"
exit $rc
