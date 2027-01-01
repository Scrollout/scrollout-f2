#!/usr/bin/env bash
# Runs in the Go container, in the directory of one module: check-go-module.sh [<package>...]
# With packages, it runs only their tests. TEST selects tests by their names.
set -euo pipefail

step() { echo "== $(basename "${PWD}"): $*"; }

first=$(find . -name '*.go' -print -quit)
if [[ -z ${first} ]]; then
  step "no Go code yet"
  exit 0
fi

if (($# > 0)); then
  step "tests with a name like \"${TEST:-}\""
  go test -race -count=1 ${TEST:+-v} -run "${TEST:-}" "$@"
  exit 0
fi
packages=$(go list ./...)

step "go.mod is complete"
go mod tidy -diff

step "golangci-lint"
golangci-lint run --allow-parallel-runners ./...

step "each ignored value has _ ="
go vet -vettool=/cache/bin/ignoredvalues ./...

step "assertions: the average for each function, and each one"
/cache/bin/assertions ../tools/assertions.tsv .

step "each .sql file has a Go function"
queries=$(find . -path './internal/*/queries/*.sql')
while read -r file; do
  if [[ -n ${file} ]] && ! grep -qx "//go:embed $(basename "${file}")" "$(dirname "${file}")"/*.go; then
    echo "${file}: no Go function uses this query" >&2
    exit 1
  fi
done <<<"${queries}"

step "govulncheck"
/cache/bin/govulncheck ./...

step "unit, contract and integration tests"
mkdir -p /cache/coverage
profile="/cache/coverage/$(basename "${PWD}").out"
go test -race -count=1 -coverpkg=./... -coverprofile="${profile}" ./...

# The share of the statements that the tests run. The mutation check says if the tests also see a fault.
table=$(go tool cover -func="${profile}")
share=${table##*[[:space:]]}
step "coverage: ${share} of the statements of Go"
step "the coverage reaches its limit"
../tools/check-coverage.sh "${share}"

# All targets run at the same time, each with a part of the processors. The output of each one stays together.
fuzz() {
  local output
  output=$(go test -run '^$' -fuzz "^$2\$" -fuzztime 5s -parallel 4 "$1" 2>&1) || {
    printf '%s\n' "${output}"
    return 1
  }
  step "fuzz $2: ${output##*fuzz: }"
}

runs=()
for package in ${packages}; do
  list=$(go test -list '^Fuzz' "${package}")
  # The last line of the list is the result of the package, not a test.
  targets=$(sed -n '/^Fuzz/p' <<<"${list}")
  for target in ${targets}; do
    fuzz "${package}" "${target}" &
    runs+=($!)
  done
done
for run in "${runs[@]}"; do wait "${run}"; done
