#!/usr/bin/env bash
# Runs in the Go container, in the directory of one module: check-go-module.sh [<package>...]
# With packages, it runs only their tests. TEST selects tests by their names.
set -euo pipefail

step() { echo "== $(basename "$PWD"): $*"; }

if [[ -z "$(find . -name '*.go' -print -quit)" ]]; then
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

step "each .sql file has a Go function"
for file in internal/store/queries/*.sql; do
  if [[ -e "$file" ]] && ! grep -qx "//go:embed $(basename "$file")" internal/store/queries/*.go; then
    echo "$file: no Go function uses this query" >&2
    exit 1
  fi
done

step "govulncheck"
/cache/bin/govulncheck ./...

step "unit, contract and integration tests"
go test -race -count=1 ./...

# All targets run at the same time, each with a part of the processors. The output of each one stays together.
fuzz() {
  local output
  output=$(go test -run '^$' -fuzz "^$2\$" -fuzztime 5s -parallel 4 "$1" 2>&1) || {
    printf '%s\n' "$output"
    return 1
  }
  step "fuzz $2: ${output##*fuzz: }"
}

runs=()
for package in $packages; do
  targets=$(go test -list '^Fuzz' "$package" | grep '^Fuzz' || true)
  for target in $targets; do
    fuzz "$package" "$target" &
    runs+=($!)
  done
done
for run in "${runs[@]}"; do wait "$run"; done
