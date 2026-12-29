#!/usr/bin/env bash
# Runs only Go tests, without the other checks: tools/test-go.sh <module>...
# With TEST=<regular expression> in the environment, it runs only the tests with a matching name, and starts only their modules.
set -euo pipefail
shopt -s extglob

root=$(cd "$(dirname "$0")/.." && pwd)
cd "${root}"

# The part after "/" is the name of a subtest. It is not the name of a function.
functions=${TEST:-}
functions=${functions//\/*([!|])/}
found=0
for module in "$@"; do
  packages=$(cd "${module}" && grep -rE --include='*_test.go' '^func (Test|Fuzz)' . \
    | awk -F: '{ name = $2; sub(/^func /, "", name); sub(/\(.*/, "", name); folder = $1; sub(/\/[^\/]*$/, "", folder); print name, folder }' \
    | FUNCTIONS="${functions}" awk '$1 ~ ENVIRON["FUNCTIONS"] { print $2 }' | sort -u)
  if [[ -n ${packages} ]]; then
    found=1
    mapfile -t folders <<<"${packages}"
    tools/check-go.sh "${module}" "${folders[@]}"
  fi
done
if ((found == 0)); then
  echo "No Go test has a name like: ${TEST:-}" >&2
  exit 1
fi
