#!/usr/bin/env bash
# Runs only Go tests, without the other checks: tools/test-go.sh <module>...
# With TEST=<regular expression> in the environment, it runs only the tests with a matching name, and starts only their modules.
set -euo pipefail
shopt -s extglob inherit_errexit

root=$(cd "$(dirname "$0")/.." && pwd)
cd "${root}"

# packages_with <pattern of the names> <module>: each package that has such a test.
packages_with() {
  (cd "$2" && grep -rE --include='*_test.go' '^func (Test|Fuzz)' .) \
    | awk -F: '{ name = $2; sub(/^func /, "", name); sub(/\(.*/, "", name); folder = $1; sub(/\/[^\/]*$/, "", folder); print name, folder }' \
    | FUNCTIONS="$1" awk '$1 ~ ENVIRON["FUNCTIONS"] { print $2 }' | sort -u
}

# The part after "/" is the name of a subtest. It is not the name of a function.
functions=${TEST:-}
functions=${functions//\/*([!|])/}
found=0
for module in "$@"; do
  packages=$(packages_with "${functions}" "${module}")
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
