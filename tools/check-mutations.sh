#!/usr/bin/env bash
# Runs in the Go container, in the directory of one module: check-mutations.sh [<commit>]
# Gremlins changes one condition at a time, and the tests must see it. With a commit, it changes only the lines that are new since then.
set -euo pipefail

options=(--config /src/tools/mutations.yaml)
if [[ -n ${1:-} ]]; then options+=(--diff "$1"); fi
echo "== $(basename "${PWD}"): mutations of the conditions"
# The progress goes the same way as the results. Otherwise, it can start in the middle of their lines.
log=$(mktemp)
status=0
/cache/bin/gremlins unleash "${options[@]}" ./... 2>&1 | tee "${log}" | grep -vE '^ +(KILLED|SKIPPED|not caught by)' || status=${PIPESTATUS[0]}
if ((status != 0)); then exit "${status}"; fi
# After such a line, Gremlins goes on and ends with a good result. But a test did not run as it does normally.
if grep -q '^ERROR' "${log}"; then
  echo "Gremlins reports an error, see the lines with ERROR." >&2
  exit 1
fi
