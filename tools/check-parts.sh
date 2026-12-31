#!/usr/bin/env bash
# Compares the acceptance parts on the runners of GitHub with the test files.
# Without this check, a new part could run on no runner, and the run would still be green.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)

echo "== parts: each acceptance part runs on one runner"
# The part "logs" runs on each runner, so the list does not name it.
files=$(find "${root}/tests/acceptance" -maxdepth 1 -name '*.spec.ts' ! -name logs.spec.ts -printf '%f\n' | sed 's/\.spec\.ts$//' | sort)
runners=$(sed -n '/^        parts:$/,/^    [a-z]/p' "${root}/.github/workflows/acceptance.yml" | sed -n 's/^          - //p' | tr ' ' '\n' | sort)
if ! diff <(echo "${files}") <(echo "${runners}"); then
  echo "The lines with < are test files without a runner. The lines with > are parts without a file, or parts on two runners." >&2
  exit 1
fi
