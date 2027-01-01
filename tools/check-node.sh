#!/usr/bin/env bash
# Runs in the Playwright container, in /src: packages, contracts, style sheets, TypeScript, JavaScript, the recorder of the CRAP score,
# and the ignored values of Lua.
set -euo pipefail

folders=(contracts admin-ui tests/acceptance tools/ignored-values)

step() { echo "== node: $*"; }

# in_folder <folder> <command>
in_folder() { (cd "$1" && "${@:2}"); }

# in_each_folder <command>: runs it in each folder with a lock file.
in_each_folder() {
  local folder
  for folder in "${folders[@]}"; do in_folder "${folder}" "$@"; done
}

# The OpenAPI files come from a new build in a copy.
check_contracts() {
  local file
  cp -R contracts /tmp/contracts
  in_folder /tmp/contracts npx tsp format --check "*.tsp"
  in_folder /tmp/contracts npm run --silent build
  for file in contracts/*.openapi.yaml; do
    diff -u "${file}" "/tmp/${file}" || {
      echo "${file} does not match its TypeSpec source. Run: make contracts" >&2
      exit 1
    }
  done
}

# check_static <pattern of the files> <script in package.json> <text if there is no file>
check_static() {
  if compgen -G "admin-ui/static/$1" >/dev/null; then
    in_folder admin-ui npm run --silent "$2"
  else
    echo "$3"
  fi
}

check_ignored_values_of_lua() {
  local files list
  files=$(find . \( -name node_modules -o -name .cache \) -prune -o -name '*.lua' -print)
  if [[ -z ${files} ]]; then
    echo "no Lua file to check" >&2
    exit 1
  fi
  mapfile -t list <<<"${files}"
  tools/ignored-values/node_modules/.bin/ast-grep scan --config tools/ignored-values/sgconfig.yml "${list[@]}"
}

step "install the packages of the lock files"
in_each_folder npm ci --no-audit --no-fund --loglevel=error

step "known vulnerabilities of the packages: npm audit"
in_each_folder npm audit --audit-level=low

step "contracts: format, build and comparison"
check_contracts

step "acceptance tests: tsc"
in_folder tests/acceptance npm run --silent types

step "admin UI: Stylelint and tsc"
check_static "*.css" styles "no style sheet yet"
check_static "*.js" types "no script yet"

step "Oxlint"
PATH="${PWD}/tests/acceptance/node_modules/.bin:${PATH}" oxlint .

step "ignored values: tsc and tests of the check"
in_folder tools/ignored-values npm run --silent types
in_folder tools/ignored-values node --test --test-reporter=dot
in_folder tools/ignored-values npx ast-grep test --skip-snapshot-tests

# The recorder uses the packages of the acceptance tests.
step "recorder of the CRAP score: tsc"
tests/acceptance/node_modules/.bin/tsc --noEmit --project tools/crap

step "ignored values: TypeScript and JavaScript"
node tools/ignored-values/check.ts tests/acceptance admin-ui tools/ignored-values tools/crap

step "ignored values: Lua"
check_ignored_values_of_lua

step "scripts of the admin UI and of the acceptance tests: tests"
in_folder tests/acceptance node --test --test-reporter=dot "scripts/*.test.ts"

step "recorder of the CRAP score: tests in Node.js and in Chromium"
in_folder tools/crap node --test --test-reporter=dot
